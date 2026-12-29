// notices prints the licenses and notices of everything that a release of inloop has
// compiled into it: Go itself, the modules, and the fonts and grammars inside them.
// "make dist" puts them into the archives as THIRD_PARTY_NOTICES.
//
// It asks go list what is linked, so a new module needs no change here. A module
// without a license is an error, so that no release goes out without one.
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
	code    = regexp.MustCompile(`(?i)\.(go|json|py|sh)$`)
)

// module is a part of the program with licenses of its own.
type module struct {
	name, dir string
	files     []string // relative to dir
}

func main() {
	out := bufio.NewWriter(os.Stdout)
	mods, err := linked("github.com/psurti/inloop")
	if err == nil {
		err = write(out, mods)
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

func write(w io.Writer, mods []module) error {
	fmt.Fprint(w, "inloop contains the software listed here. Each part keeps its own license, which follows.\nThe license of inloop itself is in the file LICENSE.\n\n")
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
