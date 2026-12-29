package git

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/psurti/inloop/internal/doc"
)

// Question is what the user asked to compare, in git's own notation.
type Question struct {
	Dir       string   // where the user started inloop. Paths are relative to it
	Revisions []string // one or two
	Paths     []string
}

// Comparison is the answer: two fixed sides, and the files that differ.
type Comparison struct {
	Question
	From, To string // names for the user
	Base     string // full identifiers. A branch that moves does not change them
	Commit   string // "" for the working files
	Files    []*doc.File
}

// Resolve finds the commits that a question names. It does not list files.
// Its errors are one line each, because they are shown in the shell.
func (r *Repo) Resolve(q Question) (*Comparison, error) {
	c := &Comparison{Question: q}
	var err error
	switch len(q.Revisions) {
	case 1:
		if err = r.sides(c, q.Revisions[0]); err != nil {
			return nil, err
		}
	case 2:
		for i, w := range q.Revisions {
			var one Comparison
			if err = r.sides(&one, w); err != nil {
				return nil, err
			}
			if one.Commit != "" {
				return nil, fmt.Errorf("%s names two sides already, so no other revision can go with it", w)
			}
			if i == 0 {
				c.Base, c.From = one.Base, w
			} else {
				c.Commit, c.To = one.Base, w
			}
		}
	default:
		return nil, errors.New("give one or two revisions")
	}
	if len(q.Paths) > 0 { // a commit against itself: git only reads the paths
		if _, err = r.gitAt(q.Dir, "", append(diffArgs("--quiet", c.Base, c.Base, "--"), q.Paths...)...); err != nil {
			return nil, errors.New(fatal(err))
		}
	}
	return c, nil
}

// sides fills in what one word names. The form is told by git's answer,
// because a word such as ":/fix a...b" has dots but names one commit.
func (r *Repo) sides(c *Comparison, w string) error {
	out, err := r.gitAt(c.Dir, "", "rev-parse", "--revs-only", "--end-of-options", w, "--")
	if err != nil {
		switch m := err.Error(); {
		case strings.Contains(m, "error: short object ID"): // a warning about a name is no error
			return fmt.Errorf("%s is too short to name one commit", w)
		case strings.Contains(m, "bad revision"):
			m = "git cannot find the revision " + w
			if _, e := os.Lstat(filepath.Join(c.Dir, w)); e == nil {
				m += ". Put paths after --"
			}
			return errors.New(m)
		}
		return errors.New(fatal(err))
	}
	var with, without []string // git puts ^ before what a range leaves out
	for _, l := range strings.Fields(string(out)) {
		if id, ok := strings.CutPrefix(l, "^"); ok {
			without = append(without, id)
		} else {
			with = append(with, l)
		}
	}
	name, alone := strings.CutSuffix(w, "^!")
	switch {
	case strings.HasSuffix(w, "^@"): // parents, of which there can be any number
		return fmt.Errorf("%s does not name one or two sides to compare", w)
	case len(with) == 2 && strings.Contains(w, "..."):
		if len(without) == 0 {
			return fmt.Errorf("%s: the two sides have no common ancestor", w)
		}
		_, c.To, _ = strings.Cut(w, "...")
		c.Base, c.Commit = without[0], with[0] // git lists the right side first
	case len(with) == 1 && alone:
		c.To, c.Commit = name, with[0]
		if len(without) > 0 {
			c.Base = without[0]
			break
		}
		raw, err := r.git("cat-file", "commit", with[0])
		if err != nil {
			return errors.New(fatal(err))
		}
		if head, _, _ := strings.Cut(string(raw), "\n\n"); strings.Contains(head, "\nparent ") {
			return fmt.Errorf("the parent of %s is not available, because this is a shallow clone", name)
		}
		c.Base, c.From = emptyTree(with[0]), "nothing"
	case len(with) == 1 && len(without) == 1:
		c.Base, c.Commit = without[0], with[0]
		if a, b, ok := strings.Cut(w, ".."); ok {
			if c.From, c.To = a, b; a == "" {
				c.From = "HEAD"
			}
		} else {
			c.To, _, _ = strings.Cut(w, "^-")
		}
	case len(with) == 1 && len(without) == 0:
		c.Base, c.From, c.To = with[0], w, "working files"
	default:
		return fmt.Errorf("%s does not name one or two sides to compare", w)
	}
	if c.To == "" {
		c.To = "HEAD"
	}
	for _, id := range []*string{&c.Base, &c.Commit} {
		if *id == "" || *id == emptyTree(*id) {
			continue
		}
		b, err := r.git("rev-parse", "--verify", "--quiet", *id+"^{commit}")
		if err != nil {
			return fmt.Errorf("%s does not name a commit. Put paths after --", w)
		}
		*id = strings.TrimSpace(string(b))
	}
	if c.From == "" {
		b, err := r.git("rev-parse", "--short", c.Base)
		if err != nil {
			return errors.New(fatal(err))
		}
		c.From = strings.TrimSpace(string(b))
		if len(with) == 2 {
			c.From = "common ancestor " + c.From
		}
	}
	return nil
}

// fatal is the line of git's message that says what is wrong.
func fatal(err error) string {
	ls := strings.Split(err.Error(), "\n")
	for _, l := range ls {
		if _, m, ok := strings.Cut(l, "fatal: "); ok {
			return m
		}
	}
	return ls[0]
}

// Compare lists the files that differ. It takes a resolved comparison.
func (r *Repo) Compare(c *Comparison) error {
	if r.Paired() {
		return r.comparePair(c)
	}
	a := []string{c.Base}
	if c.Commit != "" {
		a = append(a, c.Commit)
	}
	fs, err := r.at(c.Commit).list(c.Dir, doc.InCommit, append(append(a, "--"), c.Paths...)...)
	if err != nil {
		return err
	}
	if c.Commit == "" {
		fs, err = r.reallyChanged(c.Base, fs)
	}
	c.Files = fs
	return err
}

// reallyChanged leaves out files that were saved again without a change. git
// lists them, without line counts. Binary files never have those, so for
// them only the patch tells: it has no section for an unchanged file.
func (r *Repo) reallyChanged(base string, fs []*doc.File) ([]*doc.File, error) {
	unsure := func(f *doc.File) bool {
		return f.Status == 'M' && f.Old().Mode == f.New().Mode && f.New().ID == ""
	}
	has := map[string]bool{}
	patch := func(paths []string) (string, error) {
		a := diffArgs("--no-renames", base, "--")
		for _, p := range paths {
			a = append(a, ":(literal)"+p)
		}
		out, err := r.git(a...)
		return string(out), err
	}
	var ask []string
	for _, f := range fs {
		if !unsure(f) || !f.Binary {
			continue
		}
		if !strings.ContainsFunc(f.Path, func(c rune) bool { return c < ' ' || c == 127 || c == '"' || c == '\\' }) {
			ask = append(ask, f.Path)
			continue
		}
		s, err := patch([]string{f.Path}) // git would write this name in another form
		if err != nil {
			return nil, err
		}
		has[f.Path] = s != ""
	}
	for len(ask) > 0 {
		n := min(len(ask), 500)
		s, err := patch(ask[:n])
		if err != nil {
			return nil, err
		}
		for _, p := range ask[:n] {
			has[p] = strings.Contains(s, "diff --git a/"+p+" b/"+p+"\n")
		}
		ask = ask[n:]
	}
	var res []*doc.File
	for _, f := range fs {
		if unsure(f) && (!f.Counted || f.Binary && !has[f.Path]) {
			continue
		}
		res = append(res, f)
	}
	return res, nil
}
