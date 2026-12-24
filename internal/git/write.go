package git

import (
	"bytes"
	"errors"
	"strings"
)

// These two functions are the only ones that change a repository. Only the
// package resolve may call them.

// Stage records the working file, and with it that its conflict is resolved.
func (r *Repo) Stage(path string) error {
	_, err := r.git("add", "--", literal(path))
	return err
}

// Remove deletes the working file and records the deletion.
func (r *Repo) Remove(path string) error {
	_, err := r.git("rm", "-q", "--", literal(path))
	return err
}

// CheckStaged compares the index with the working file. want is false if the
// file must be gone.
func (r *Repo) CheckStaged(path string, want bool) error {
	out, err := r.git("ls-files", "-s", "-z", "--full-name", "--", literal(path))
	if err != nil {
		return err
	}
	var id string
	n := 0
	for _, l := range strings.Split(string(out), "\x00") {
		head, name, ok := strings.Cut(l, "\t")
		p := strings.Fields(head)
		if !ok || name != path || len(p) != 3 {
			continue
		}
		if p[2] != "0" {
			return errors.New("git still records a conflict")
		}
		id = p[1]
		n++
	}
	if !want {
		if n > 0 {
			return errors.New("git still records the file")
		}
		return nil
	}
	if n != 1 {
		return errors.New("git does not record the file")
	}
	h, err := r.git("hash-object", "--path="+path, "--", r.Working(path))
	if err != nil {
		return err
	}
	if string(bytes.TrimSpace(h)) != id {
		return errors.New("the staged content differs from the file")
	}
	return nil
}
