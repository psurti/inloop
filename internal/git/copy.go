package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// A hidden copy is a repository of inloop's own, for a project of which the user has
// no clone. It has no branches and no files, only what is downloaded: at first
// two commits of a pull request without their history, then the history without
// the contents of files, and old contents when something needs them. Its folder
// is named inloop-copy-PROCESS-RANDOM, after the process that uses it, and holds:
//
//	copy/NAME    the repository
//	worktrees    its temporary worktrees, with a record beside each
//	ready        made last. Without it, nobody has used the copy yet
//
// The folder goes when inloop ends, unless it holds work of the user.

// Strays are the variables that would lead git from a hidden copy to another
// repository, or its settings to another file.
var Strays = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_SHALLOW_FILE", "GIT_GRAFT_FILE", "GIT_CONFIG",
}

const (
	kept  = "refs/inloop/" // what inloop itself keeps in a hidden copy
	ours  = "inloop-copy-" // the start of its folder's name, which nobody else uses
	going = "gone-"        // comes before that while the folder is being deleted
)

var copyName = regexp.MustCompile(`^(` + going + `)?` + ours + `([0-9]+)-[0-9]+$`)

// NewCopy makes a hidden copy below a folder. The address is that of a project
// on GitHub, over https. gh is the path of the command that knows the login.
func NewCopy(ctx context.Context, below, address, gh string) (*Repo, error) {
	host, path, _ := place(address)
	if path == "" {
		return nil, errors.New("this is not the address of a project: " + address)
	}
	if !filepath.IsAbs(below) { // SweepCopies would never look there
		return nil, errors.New("this is not a full path: " + below)
	}
	if err := os.MkdirAll(below, 0o700); err != nil {
		return nil, err
	}
	below, err := filepath.EvalSymlinks(below) // as git and language servers write it
	if err != nil {
		return nil, err
	}
	own, err := os.MkdirTemp(below, ours+strconv.Itoa(os.Getpid())+"-")
	if err != nil {
		return nil, err
	}
	r := &Repo{Top: filepath.Join(own, "copy", filepath.Base(path)), folder: own, turn: make(chan struct{}, 1), ctx: ctx}
	r.Dir = filepath.Join(r.Top, ".git")
	if err := r.furnish(address, host, gh); err != nil {
		os.RemoveAll(own)
		return nil, err
	}
	return r, nil
}

func (r *Repo) furnish(address, host, gh string) error {
	if err := os.MkdirAll(r.Top, 0o700); err != nil {
		return err
	}
	// GitHub has only projects with SHA-1, whatever the user's git prefers.
	if _, err := r.git("-c", "core.hooksPath=/dev/null", "init", "--quiet", "--template=", "--object-format=sha1", "--initial-branch=main"); err != nil {
		return err
	}
	helper := "credential.https://" + host + ".helper"
	for _, s := range [][2]string{
		{"core.hooksPath", "/dev/null"},
		{"core.logAllRefUpdates", "true"}, // Drop looks there for commits of the user
		{"gc.auto", "0"},
		{"maintenance.auto", "false"},
		// Without a rule for branches, a plain git fetch in a worktree makes no
		// reference that looks like work of the user.
		{"remote.origin.url", address},
		{"remote.origin.tagOpt", "--no-tags"},
		// git may lack contents of files, and knows where to get them.
		{"remote.origin.promisor", "true"},
		{"remote.origin.partialclonefilter", "blob:none"},
		// Downloads that git starts by itself have no other time limit.
		{"http.lowSpeedLimit", "1"},
		{"http.lowSpeedTime", strconv.Itoa(int(stall.Seconds()))},
		// Longer than a rule of the user that turns all of https into ssh.
		{"url." + address + ".insteadOf", address},
		{helper, ""}, // forgets the user's own
		{helper, "!'" + strings.ReplaceAll(gh, "'", `'\''`) + "' auth git-credential"},
	} {
		if _, err := r.git("config", "--add", s[0], s[1]); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(r.folder, "ready"), nil, 0o600)
}

// Hidden tells whether this is a hidden copy.
func (r *Repo) Hidden() bool { return r != nil && r.folder != "" }

// Trees is the folder for the worktrees of a hidden copy.
func (r *Repo) Trees() string { return filepath.Join(r.folder, "worktrees") }

// alone waits until no other download runs in a hidden copy. Two at once would
// disturb each other's record of where the history is cut off.
func (r *Repo) alone(ctx context.Context) (done func(), err error) {
	select {
	case r.turn <- struct{}{}:
		return func() { <-r.turn }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// bring fetches commits into a hidden copy. The first ones come with all their
// files and no history. Once the history is there, --depth would cut it off
// again, so only the new commits come, without the contents of files.
func (r *Repo) bring(ctx context.Context, ids []string) error {
	done, err := r.alone(ctx)
	if err != nil {
		return err
	}
	defer done()
	how := []string{"--no-filter", "--depth=1"}
	if r.hasHistory() {
		how = []string{"--filter=blob:none"}
	}
	if err := r.fetch(ctx, "origin", nil, append(how, "--", "origin"), ids); err != nil {
		return err
	}
	return r.keep(ids)
}

// hasHistory tells whether History has succeeded. It ends all cuts at once.
func (r *Repo) hasHistory() bool {
	out, err := r.git("for-each-ref", "--count=1", kept)
	return err == nil && len(out) > 0 && !r.Shallow()
}

// History downloads the history of commits that a hidden copy has, without the
// contents of files.
func (r *Repo) History(ctx context.Context, ids ...string) error {
	done, err := r.alone(ctx)
	if err != nil {
		return err
	}
	defer done()
	if r.hasHistory() {
		return nil
	}
	return r.fetch(ctx, "origin", nil, []string{"--filter=blob:none", "--unshallow", "--", "origin"}, ids)
}

// Ready downloads what a comparison of two commits needs in a hidden copy.
// Without a base, that is the first parent. git itself knows best what it
// needs: also attributes, and the files that it compares to find a rename.
func (r *Repo) Ready(ctx context.Context, base, commit string) error {
	if !r.Hidden() {
		return nil
	}
	if base == "" {
		base = emptyTree(commit)
		if out, err := r.offline(ctx, nil, "", "rev-parse", "--verify", "--quiet", commit+"^1"); err == nil {
			base = strings.TrimSpace(string(out))
		}
	}
	done, err := r.alone(ctx)
	if err != nil {
		return err
	}
	defer done()
	_, err = r.online(ctx, commit, append(listArgs(), base, commit, "--")...)
	return err
}

// files downloads the files of a commit that a hidden copy lacks.
func (r *Repo) files(ctx context.Context, commit string) error {
	done, err := r.alone(ctx)
	if err != nil {
		return err
	}
	defer done()
	return r.missing(ctx, "--no-walk", commit)
}

// versions downloads what blame needs of a file. git would fetch the versions
// one by one, which takes minutes for a file with a long history.
func (r *Repo) versions(ctx context.Context, commit, path string) error {
	out, err := r.online(ctx, "", "log", "--follow", "-M", "--raw", "--no-abbrev", "-z", "--format=", commit, "--", ":(literal)"+path)
	if err != nil {
		return err
	}
	args, seen := []string{commit, "--", ":(literal)" + path}, map[string]bool{path: true}
	t := strings.Split(string(out), "\x00")
	for i := 0; i < len(t); i++ {
		m := strings.Fields(t[i])
		if len(m) < 5 || !strings.HasPrefix(m[0], ":") {
			continue
		}
		n := 1
		if m[4][0] == 'R' || m[4][0] == 'C' {
			n = 2
		}
		for ; n > 0 && i+1 < len(t); n-- {
			if i++; !seen[t[i]] {
				seen[t[i]] = true
				args = append(args, ":(literal)"+t[i])
			}
		}
	}
	return r.missing(ctx, args...)
}

// missing downloads in one go the contents that git rev-list finds missing.
func (r *Repo) missing(ctx context.Context, args ...string) error {
	out, err := r.offline(ctx, nil, "", append([]string{"rev-list", "--objects", "--missing=print"}, args...)...)
	if err != nil {
		return err
	}
	var ids []byte
	for l := range strings.Lines(string(out)) {
		if id, ok := strings.CutPrefix(l, "?"); ok {
			ids = append(ids, id...)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return r.fetch(ctx, "origin", ids, []string{"--filter=blob:none", "--stdin", "--", "origin"}, nil)
}

// keep makes references to commits. git tells a server only about commits with
// a reference, and would otherwise fetch everything again.
func (r *Repo) keep(ids []string) error {
	for _, id := range ids {
		if _, err := r.git("update-ref", kept+id, id); err != nil {
			return err
		}
	}
	return nil
}

// treeName is that of the folder around a worktree of inloop: process, commit and a
// random part.
var treeName = regexp.MustCompile(`^[0-9]+-[0-9a-f]+-[0-9]+$`)

// made tells whether inloop itself made a worktree of a hidden copy. The user can
// add others anywhere, also beside it.
func (r *Repo) made(tree string) bool {
	own := filepath.Dir(tree)
	return filepath.Base(tree) == filepath.Base(r.Top) && treeName.MatchString(filepath.Base(own)) && same(filepath.Dir(own), r.Trees())
}

// finder is a file that the Finder puts into folders that it shows.
const finder = ".DS_Store"

// others tells whether a folder holds anything that is not expected there.
func others(dir string, expected func(name string) bool) (bool, error) {
	es, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return true, err
	}
	return slices.ContainsFunc(es, func(e os.DirEntry) bool {
		return e.Name() != finder && !expected(e.Name())
	}), nil
}

// added tells whether the user has put files into a hidden copy, outside of its
// worktrees.
func (r *Repo) added() (bool, error) {
	is := func(names ...string) func(string) bool {
		return func(n string) bool { return slices.Contains(names, n) }
	}
	name := filepath.Base(r.Top)
	for _, x := range []struct {
		dir      string
		expected func(string) bool
	}{
		{r.folder, is("copy", "worktrees", "ready")},
		{filepath.Dir(r.Top), is(name)},
		{r.Top, is(".git")}, // inloop checks nothing out there
		{r.Trees(), func(n string) bool { return treeName.MatchString(strings.TrimSuffix(n, ".status")) }},
	} {
		if found, err := others(x.dir, x.expected); found || err != nil {
			return true, err
		}
	}
	es, err := os.ReadDir(r.Trees())
	if err != nil && !os.IsNotExist(err) {
		return true, err
	}
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		if found, err := others(filepath.Join(r.Trees(), e.Name()), is(name)); found || err != nil {
			return true, err
		}
	}
	return false, nil
}

// inUse tells whether a hidden copy holds work of the user: a stash, a branch,
// a worktree that Drop has kept or that inloop did not make, anything else that git
// has stored, or other files. In doubt it does.
func (r *Repo) inUse() (bool, error) {
	out, err := r.git("for-each-ref", "--format=%(refname)")
	if err != nil {
		return true, err
	}
	for _, l := range strings.Fields(string(out)) {
		if !strings.HasPrefix(l, kept) {
			return true, nil
		}
	}
	if out, err = r.git("worktree", "list", "--porcelain", "-z"); err != nil {
		return true, err
	}
	for _, l := range strings.Split(string(out), "\x00") {
		d, ok := strings.CutPrefix(l, "worktree ")
		if !ok || same(d, r.Top) {
			continue
		}
		if r.made(d) {
			if _, err := os.Stat(record(d)); os.IsNotExist(err) { // it holds no work
				continue
			}
		}
		return true, nil // also if its folder is gone. Its commits are here
	}
	if own, err := r.wrote(); own || err != nil {
		return true, err
	}
	return r.added()
}

// wrote tells whether git has stored anything in a hidden copy that was not
// downloaded, such as a commit that nothing leads to any more. Downloads arrive
// as packs. git stores what the user makes in single files, and git gc puts those
// that nothing leads to into a pack with a file of times.
func (r *Repo) wrote() (bool, error) {
	objects := filepath.Join(r.Dir, "objects")
	es, err := os.ReadDir(objects)
	if err != nil {
		return true, err
	}
	for _, e := range es {
		if len(e.Name()) != 2 {
			continue
		}
		if found, err := others(filepath.Join(objects, e.Name()), func(string) bool { return false }); found || err != nil {
			return true, err
		}
	}
	return others(filepath.Join(objects, "pack"), func(n string) bool { return filepath.Ext(n) != ".mtimes" })
}

// RemoveCopy deletes a hidden copy, after its worktrees have been dropped. It
// keeps one that holds work of the user, or that git cannot look into. left is
// the folder that is still there, and empty if all is gone.
func (r *Repo) RemoveCopy() (left string, err error) {
	if used, err := r.inUse(); used {
		return r.folder, err
	}
	return discard(r.folder)
}

// discard deletes the folder of a hidden copy. Its new name lets a later start
// of inloop finish the work. left is as for RemoveCopy.
func discard(folder string) (left string, err error) {
	below, name := filepath.Split(folder)
	if !strings.HasPrefix(name, going) {
		next := filepath.Join(below, going+name)
		if err := os.Rename(folder, next); err != nil {
			return folder, err
		}
		folder = next
	}
	err = os.RemoveAll(folder)
	for i := 0; err != nil && i < 5; i++ { // a program that is just ending can still write there
		time.Sleep(50 * time.Millisecond)
		err = os.RemoveAll(folder)
	}
	if err != nil {
		return folder, err
	}
	return "", nil
}

// SweepCopies removes the hidden copies below a folder that a crash left
// behind. It leaves those alone that it cannot look into.
func SweepCopies(ctx context.Context, below string) {
	if !filepath.IsAbs(below) { // without a home folder. Never sweep the current one
		return
	}
	below, err := filepath.EvalSymlinks(below)
	if err != nil {
		return // there have never been any
	}
	es, _ := os.ReadDir(below)
	for _, e := range es {
		m := copyName.FindStringSubmatch(e.Name())
		if m == nil || !e.IsDir() { // a symbolic link is no folder here
			continue
		}
		own := filepath.Join(below, e.Name())
		n, err := strconv.Atoi(m[2])
		if err != nil || syscall.Kill(n, 0) != syscall.ESRCH {
			continue
		}
		_, err = os.Stat(filepath.Join(own, "ready"))
		if m[1] != "" || os.IsNotExist(err) {
			discard(own)
			continue
		}
		in, err := os.ReadDir(filepath.Join(own, "copy"))
		in = slices.DeleteFunc(in, func(e os.DirEntry) bool { return e.Name() == finder })
		if _, git := exec.LookPath("git"); git != nil || err != nil || len(in) != 1 {
			continue
		}
		r := &Repo{Top: filepath.Join(own, "copy", in[0].Name()), folder: own, ctx: ctx}
		r.Dir = filepath.Join(r.Top, ".git")
		r.SweepTrees(r.Trees())
		r.RemoveCopy()
	}
}

// same tells whether two paths lead to one folder. On most Macs they can differ
// in upper and lower case.
func same(a, b string) bool {
	if a == b {
		return true
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// record is the file that says how a worktree that inloop made was at first.
// Without it, the worktree holds no work: its checkout never ended, or Drop had
// already found none.
func record(tree string) string { return filepath.Dir(tree) + ".status" }
