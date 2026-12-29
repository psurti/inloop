// notices prints the licenses and notices of everything that a release of inloop has
// compiled into it: Go itself, the modules, and the fonts and grammars inside them.
// "make dist" puts them into the archives as THIRD_PARTY_NOTICES.
//
// It asks go list what is linked, so a new module needs no change here. A module
// without a license is an error, so that no release goes out without one. So is a
// grammar for syntax colours under the GPL or the like, which the Makefile leaves out.
// The grammars of TextMate under the MPL stay, with links to their source.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	// systems are those of DIST in the Makefile. Some modules are linked only on one.
	systems = [][2]string{{"darwin", "arm64"}, {"darwin", "amd64"}, {"linux", "arm64"}, {"linux", "amd64"}}

	license = regexp.MustCompile(`(?i)^(un)?(licen[sc]e|copying|ofl)([-._].*)?$`)
	notice  = regexp.MustCompile(`(?i)^(notice|patents|copyright|third[-_]party[-_](notices?|licen[sc]es?))([-._].*)?$`)
	copied  = regexp.MustCompile(`GPL|MPL|EPL|CDDL|EUPL`) // these ask for more than a notice
	// row is a grammar of TextMate in the list of its library: name, scope, license, source.
	row  = regexp.MustCompile("(?m)^\\| `([^`]+)` \\| [^|]* \\| ([^|]+?) \\| (.*) \\|$")
	link = regexp.MustCompile(`\]\((https://[^)]+)\)`)
	code = regexp.MustCompile(`(?i)\.(go|json|py|sh)$`)
)

// module is a part of the program with licenses of its own.
type module struct {
	name, dir string
	files     []string // relative to dir
	embedded  []string // names of all files that its packages embed
}

func main() {
	out := bufio.NewWriter(os.Stdout)
	mods, err := linked("github.com/psurti/inloop")
	var without, sources []string
	if err == nil {
		without, err = grammars(mods)
	}
	if err == nil {
		sources, err = textMate(mods)
	}
	if err == nil {
		err = write(out, mods, without, sources)
	}
	if err := errors.Join(err, out.Flush()); err != nil {
		fmt.Fprintln(os.Stderr, "notices:", err)
		os.Exit(1)
	}
}

// linked finds what is compiled into a program on any of the systems, Go first.
func linked(program string) ([]module, error) {
	root, err := goCommand(nil, "env", "GOROOT")
	if err != nil {
		return nil, err
	}
	std := module{name: "Go", dir: strings.TrimSpace(string(root))}
	if std.files, err = legal(std.dir, "."); err != nil {
		return nil, err
	}

	mods := map[string]*module{}
	for _, s := range systems {
		env := []string{"GOOS=" + s[0], "GOARCH=" + s[1], "CGO_ENABLED=0"}
		b, err := goCommand(env, "list", "-deps", "-json=Dir,EmbedFiles,Module", program)
		if err != nil {
			return nil, err
		}
		for d := json.NewDecoder(bytes.NewReader(b)); ; {
			var p struct {
				Dir        string
				EmbedFiles []string
				Module     *struct {
					Path, Version, Dir string
					Main               bool
				}
			}
			if err := d.Decode(&p); err == io.EOF {
				break
			} else if err != nil {
				return nil, err
			}
			if p.Module == nil || p.Module.Main {
				continue
			}
			m := mods[p.Module.Path]
			if m == nil {
				m = &module{name: p.Module.Path + " " + p.Module.Version, dir: p.Module.Dir}
				mods[p.Module.Path] = m
			}
			if err := m.add(p.Dir, p.EmbedFiles); err != nil {
				return nil, err
			}
		}
	}
	all := []module{std}
	for _, m := range mods {
		slices.Sort(m.files)
		m.files = slices.Compact(m.files)
		all = append(all, *m)
	}
	slices.SortFunc(all[1:], func(a, b module) int { return strings.Compare(a.name, b.name) })
	return all, nil
}

// add takes the licenses that cover a package: those in its folder, in the folders of
// the files it embeds, and in every folder above them up to the module's.
func (m *module) add(dir string, embedded []string) error {
	m.embedded = append(m.embedded, embedded...)
	dirs := map[string]bool{}
	for _, f := range append([]string{"."}, embedded...) {
		rel, err := filepath.Rel(m.dir, filepath.Join(dir, f))
		if err != nil {
			return err
		}
		if f != "." {
			rel = filepath.Dir(rel)
		}
		for ; !dirs[rel]; rel = filepath.Dir(rel) {
			dirs[rel] = true
		}
	}
	for d := range dirs {
		files, err := legal(m.dir, d)
		if err != nil {
			return err
		}
		m.files = append(m.files, files...)
	}
	return nil
}

// legal lists the licenses and notices in one folder.
func legal(root, dir string) (files []string, err error) {
	list, err := os.ReadDir(filepath.Join(root, dir))
	for _, f := range list {
		n := f.Name()
		if f.Type().IsRegular() && !code.MatchString(n) && (license.MatchString(n) || notice.MatchString(n)) {
			files = append(files, filepath.Join(dir, n))
		}
	}
	return files, err
}

// grammars returns the grammars of Tree-sitter that inloop must not contain, by the list
// of licenses that their library has. It is an error if one is compiled in.
func grammars(mods []module) (without []string, err error) {
	const library = "github.com/odvcencio/gotreesitter "
	i := slices.IndexFunc(mods, func(m module) bool { return strings.HasPrefix(m.name, library) })
	if i < 0 {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(mods[i].dir, "licenses", "grammars.json"))
	if err != nil {
		return nil, err
	}
	var list struct {
		Entries []struct{ Name, SPDX string }
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	if len(list.Entries) == 0 {
		return nil, fmt.Errorf("%s lists no licenses of grammars", mods[i].name)
	}
	var found []string
	for _, g := range list.Entries {
		if copied.MatchString(g.SPDX) {
			without = append(without, g.Name)
			if slices.Contains(mods[i].embedded, "grammar_blobs/"+g.Name+".bin") {
				found = append(found, g.Name+" ("+g.SPDX+")")
			}
		}
	}
	if found != nil {
		return nil, fmt.Errorf("these grammars must not be in inloop: %s. Run this with make, and see NO_GRAMMARS in the Makefile", strings.Join(found, ", "))
	}
	return without, nil
}

// textMate returns where the source is of each grammar of TextMate under the MPL, which
// asks for that. It is an error if one has no link, or is under the GPL or the like.
func textMate(mods []module) (sources []string, err error) {
	const library = "github.com/eugenioenko/textmate-go "
	i := slices.IndexFunc(mods, func(m module) bool { return strings.HasPrefix(m.name, library) })
	if i < 0 {
		return nil, nil
	}
	b, err := os.ReadFile(filepath.Join(mods[i].dir, "grammars", "MANIFEST.md"))
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	for _, r := range row.FindAllStringSubmatch(string(b), -1) {
		name, spdx := r[1], r[2]
		listed["data/"+name+".json.gz"] = true
		if !copied.MatchString(spdx) {
			continue
		}
		l := link.FindStringSubmatch(r[3])
		if spdx != "MPL-2.0" || l == nil {
			return nil, fmt.Errorf("the TextMate grammar %s must not be in inloop: its license is %s, and its source %q", name, spdx, r[3])
		}
		sources = append(sources, name+" ("+spdx+"): "+l[1])
	}
	for _, f := range mods[i].embedded {
		if strings.HasPrefix(f, "data/") && !listed[f] {
			return nil, fmt.Errorf("%s does not list the license of %s", mods[i].name, f)
		}
	}
	return sources, nil
}

func write(w io.Writer, mods []module, without, sources []string) error {
	fmt.Fprint(w, "inloop contains the software listed here. Each part keeps its own license, which follows.\nThe license of inloop itself is in the file LICENSE.\n\n")
	if len(without) > 0 {
		fmt.Fprintf(w, "The notices of gotreesitter cover all of its grammars. inloop does not contain these: %s.\n\n", strings.Join(without, ", "))
	}
	if len(sources) > 0 {
		fmt.Fprint(w, "These grammars of textmate-go are under the Mozilla Public License 2.0, whose text is below. Their source is here:\n\n")
		for _, s := range sources {
			fmt.Fprintf(w, "  %s\n", s)
		}
		fmt.Fprint(w, "\nThe parts of inloop are:\n\n")
	}
	for _, m := range mods {
		if !slices.ContainsFunc(m.files, func(f string) bool { return license.MatchString(filepath.Base(f)) }) {
			return fmt.Errorf("%s has no license in %s", m.name, m.dir)
		}
		fmt.Fprintf(w, "  %s\n", m.name)
	}
	for _, m := range mods {
		for _, f := range m.files {
			b, err := os.ReadFile(filepath.Join(m.dir, f))
			if err != nil {
				return err
			}
			line := strings.Repeat("=", 80)
			fmt.Fprintf(w, "\n%s\n%s: %s\n%s\n\n%s\n", line, m.name, filepath.ToSlash(f), line, bytes.TrimRight(b, "\r\n"))
		}
	}
	return nil
}

func goCommand(env []string, args ...string) ([]byte, error) {
	c := exec.Command("go", args...)
	c.Env = append(os.Environ(), env...)
	c.Stderr = os.Stderr
	b, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s: %w", strings.Join(args, " "), err)
	}
	return b, nil
}
