package git

import (
	"fmt"
	"os"
	"strings"
	"syscall"
)

// Look sums up what is uncommitted and where the branch is, to compare with an
// earlier look. It is much quicker than Changes, and writes nothing.
func (r *Repo) Look() (string, error) {
	// Other branches do not matter, so git need not count commits.
	out, err := r.git("status", "--porcelain=v2", "-z", "--branch", "--no-ahead-behind", "--untracked-files=all")
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if op := r.operation(); op != nil {
		b.WriteString(op.Name)
	}
	t := strings.Split(string(out), "\x00")
	for i := 0; i < len(t); i++ {
		l := t[i]
		if l == "" || strings.HasPrefix(l, "# branch.upstream ") || strings.HasPrefix(l, "# branch.ab ") {
			continue
		}
		b.WriteString("\x00" + l)
		n := map[byte]int{'1': 9, '2': 10, 'u': 11, '?': 2}[l[0]] // the path is the last of so many words
		p := strings.SplitN(l, " ", max(n, 1))
		if n == 0 || len(p) < n {
			continue
		}
		if l[0] == '2' && i+1 < len(t) {
			i++
			b.WriteString("\x00" + t[i]) // the old path
		}
		// git says that a file is modified, but not that it was modified again.
		path := r.Working(p[n-1])
		s, err := os.Lstat(path)
		if err != nil {
			b.WriteString("\x00gone")
			continue
		}
		fmt.Fprintf(&b, "\x00%d %d %v", s.Size(), s.ModTime().UnixNano(), s.Mode())
		if y, ok := s.Sys().(*syscall.Stat_t); ok {
			fmt.Fprintf(&b, " %d", y.Ino)
		}
		if n > 2 && p[2][0] == 'S' && s.IsDir() { // nor does it name the commit of a submodule
			if id, err := r.gitAt(path, "", "rev-parse", "HEAD"); err == nil {
				b.Write(id)
			}
		}
	}
	return b.String(), nil
}
