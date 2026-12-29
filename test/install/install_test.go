// Package install tests install.sh with stand-ins for curl, gh, uname and sysctl, so
// that it needs no network and never sees the real home folder.
package install

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	// curl serves the files below $STAND/public, and answers 404 for others, or what is in
	// $STAND/answer. It insists on the options without which the real one would do
	// something else: follow redirects, fail after an error, and not wait for ever.
	curl = `#!/bin/sh
for o in -fsSL "-w %{http_code}" --connect-timeout --speed-limit --speed-time; do
	case " $* " in *" $o "*) ;; *) echo "curl needs $o" >&2; exit 2 ;; esac
done
while [ $# -gt 0 ]; do
	case $1 in
	-o) out=$2; shift ;;
	https://*) url=$1 ;;
	esac
	shift
done
echo "curl $url" >>"$STAND/log"
if [ -e "$STAND/hang" ]; then echo part >"$out"; : >"$STAND/started"; exec sleep 60; fi
if [ -e "$STAND/offline" ]; then echo "curl: (6) Could not resolve host" >&2; printf 000; exit 6; fi
file=$STAND/public/${url#https://github.com/psurti/inloop/releases/}
if [ -e "$STAND/answer" ]; then cat "$STAND/answer"; exit 22; fi
if [ ! -e "$file" ]; then echo "curl: (22) error: 404" >&2; printf 404; exit 22; fi
cp "$file" "$out"
printf 200
`
	// gh serves those below $STAND/private to users who are logged in.
	gh = `#!/bin/sh
echo "gh $*" >>"$STAND/log"
[ "$1 $2" = "release download" ] || exit 2
shift 2
tag=latest
while [ $# -gt 0 ]; do
	case $1 in
	-R) [ "$2" = github.com/psurti/inloop ] || exit 2; shift ;;
	-p) name=$2; shift ;;
	-D) dir=$2; shift ;;
	*) tag=$1 ;;
	esac
	shift
done
if [ -e "$STAND/loggedout" ]; then echo "please run: gh auth login" >&2; exit 4; fi
if [ ! -e "$STAND/private/$tag/$name" ]; then echo "release not found" >&2; exit 1; fi
cp "$STAND/private/$tag/$name" "$dir/$name"
`
)

var systems = []string{"macos-arm64", "macos-x86_64", "linux-aarch64", "linux-x86_64"}

type stand struct {
	*testing.T
	dir, home, tmp, bin string
	shell               string
	env                 []string
}

// setUp makes a public newest release v2.0.0, and v1.0.0 beside it.
func setUp(t *testing.T) *stand {
	t.Helper()
	d := t.TempDir()
	s := &stand{T: t, dir: d, home: filepath.Join(d, "home"), tmp: filepath.Join(d, "tmp"), bin: filepath.Join(d, "bin"), shell: "sh"}
	for _, p := range []string{s.home, s.tmp, s.bin} {
		s.check(os.MkdirAll(p, 0o755))
	}
	s.write("home/.zshrc", "# mine\n")
	s.write("home/.bashrc", "# mine\n")
	// Only these commands exist, so that a test can leave one out. Each runs with the real
	// PATH, because it may itself be a script that needs other commands.
	real := func(name, before string) (string, bool) {
		p, err := exec.LookPath(name)
		return "#!/bin/sh\n" + before + "PATH='" + os.Getenv("PATH") + "' exec '" + p + "' ", err == nil
	}
	for _, name := range []string{"awk", "cat", "chmod", "cp", "gzip", "mkdir", "mktemp", "mv", "rm", "sleep", "tar"} {
		text, ok := real(name, "")
		if !ok {
			t.Fatalf("there is no %s", name)
		}
		s.command(name, text+"\"$@\"\n")
	}
	if text, ok := real("shasum", ""); ok {
		s.command("shasum", text+"\"$@\"\n")
		s.command("sha256sum", text+"-a 256 \"$@\"\n")
	} else if text, ok := real("sha256sum", ""); ok {
		s.command("sha256sum", text+"\"$@\"\n")
		text, _ = real("sha256sum", "shift 2\n") // without -a 256
		s.command("shasum", text+"\"$@\"\n")
	} else {
		t.Fatal("there is no shasum or sha256sum")
	}
	s.command("curl", curl)
	s.command("gh", gh)
	s.system("Linux", "x86_64", "")
	s.release("public/latest/download", "v2.0.0")
	s.release("public/download/v1.0.0", "v1.0.0")
	return s
}

func (s *stand) check(err error) {
	s.Helper()
	if err != nil {
		s.Fatal(err)
	}
}

func (s *stand) write(name, text string) {
	s.Helper()
	p := filepath.Join(s.dir, name)
	s.check(os.MkdirAll(filepath.Dir(p), 0o755))
	s.check(os.WriteFile(p, []byte(text), 0o644))
}

func (s *stand) read(p string) string {
	s.Helper()
	b, err := os.ReadFile(p)
	s.check(err)
	return string(b)
}

func (s *stand) command(name, text string) {
	s.Helper()
	s.check(os.WriteFile(filepath.Join(s.bin, name), []byte(text), 0o755))
}

func (s *stand) without(name string) { s.Helper(); s.check(os.Remove(filepath.Join(s.bin, name))) }

// system sets what uname says, and sysctl about Rosetta. Without that, sysctl fails.
func (s *stand) system(os, cpu, rosetta string) {
	s.command("uname", "#!/bin/sh\ncase $1 in -s) echo "+os+" ;; -m) echo "+cpu+" ;; esac\n")
	say := "exit 1"
	if rosetta != "" {
		say = `[ "$*" = "-n sysctl.proc_translated" ] && echo ` + rosetta
	}
	s.command("sysctl", "#!/bin/sh\n"+say+"\n")
}

// release makes the files of a release, whose programs say their version and system.
func (s *stand) release(folder, version string) {
	s.Helper()
	var sums strings.Builder
	for _, sys := range systems {
		a := archive(s.T, "#!/bin/sh\necho inloop "+version+" "+sys+"\n")
		s.write(folder+"/inloop-"+sys+".tar.gz", a)
		fmt.Fprintf(&sums, "%x  inloop-%s.tar.gz\n", sha256.Sum256([]byte(a)), sys)
	}
	s.write(folder+"/checksums.txt", sums.String())
}

func archive(t *testing.T, program string) string {
	t.Helper()
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for _, f := range []struct {
		name, text string
		mode       int64
	}{{"inloop", program, 0o755}, {"LICENSE", "a license\n", 0o644}, {"THIRD_PARTY_NOTICES", "notices\n", 0o644}} {
		err := w.WriteHeader(&tar.Header{Name: f.name, Mode: f.mode, Size: int64(len(f.text))})
		_, err2 := w.Write([]byte(f.text))
		if err := errors.Join(err, err2); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// private moves the releases to where only gh finds them.
func (s *stand) private() {
	s.Helper()
	s.check(os.RemoveAll(filepath.Join(s.dir, "public")))
	s.release("private/latest", "v2.0.0")
	s.release("private/v1.0.0", "v1.0.0")
}

// start gives the script to the shell as "curl ... | sh" does. Reading it here also makes
// Go run the tests again when it changes.
func (s *stand) start(script string) (*exec.Cmd, *bytes.Buffer) {
	s.Helper()
	sh, err := exec.LookPath(s.shell)
	s.check(err)
	c := exec.Command(sh)
	c.Stdin = strings.NewReader(script)
	c.Env = append([]string{"HOME=" + s.home, "TMPDIR=" + s.tmp, "PATH=" + s.bin, "STAND=" + s.dir}, s.env...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.WaitDelay = 10 * time.Second
	out := &bytes.Buffer{}
	c.Stdout, c.Stderr = out, out
	s.check(c.Start())
	return c, out
}

func (s *stand) script() string { s.Helper(); return s.read("../../install.sh") }

// run also checks that nothing temporary is left, and that the shell's files are as before.
func (s *stand) run(works bool) string {
	s.Helper()
	c, out := s.start(s.script())
	err := c.Wait()
	if (err == nil) != works {
		s.Fatalf("ended with %v:\n%s", err, out)
	}
	s.tidy()
	return out.String()
}

func (s *stand) tidy() {
	s.Helper()
	left, err := os.ReadDir(s.tmp)
	s.check(err)
	hidden, err := filepath.Glob(filepath.Join(s.home, ".local/bin/.inloop*"))
	s.check(err)
	if len(left)+len(hidden) > 0 {
		s.Errorf("temporary files are left: %v %v", left, hidden)
	}
	for _, f := range []string{".zshrc", ".bashrc"} {
		if got := s.read(filepath.Join(s.home, f)); got != "# mine\n" {
			s.Errorf("%s changed: %q", f, got)
		}
	}
}

func (s *stand) installed() string { return filepath.Join(s.home, ".local/bin/inloop") }

// old installs a program that has to survive failures.
func (s *stand) old() {
	s.Helper()
	s.write("home/.local/bin/inloop", "old")
}

func (s *stand) contains(got string, want ...string) {
	s.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			s.Errorf("%q is missing in:\n%s", w, got)
		}
	}
}

func (s *stand) lacks(got string, not ...string) {
	s.Helper()
	for _, w := range not {
		if strings.Contains(got, w) {
			s.Errorf("%q should not be in:\n%s", w, got)
		}
	}
}

func TestSystems(t *testing.T) {
	for _, c := range []struct{ os, cpu, rosetta, want string }{
		{"Darwin", "arm64", "0", "macos-arm64"},
		{"Darwin", "x86_64", "", "macos-x86_64"},
		{"Darwin", "x86_64", "0", "macos-x86_64"},
		{"Darwin", "x86_64", "1", "macos-arm64"},
		{"Linux", "aarch64", "", "linux-aarch64"},
		{"Linux", "arm64", "", "linux-aarch64"},
		{"Linux", "x86_64", "", "linux-x86_64"},
		{"Linux", "amd64", "", "linux-x86_64"},
	} {
		t.Run(c.os+" "+c.cpu+" "+c.rosetta, func(t *testing.T) {
			s := setUp(t)
			s.system(c.os, c.cpu, c.rosetta)
			s.contains(s.run(true), "Installed inloop v2.0.0 "+c.want+" as "+s.installed())
		})
	}
	for _, c := range [][2]string{{"FreeBSD", "amd64"}, {"Linux", "riscv64"}} {
		t.Run(c[0]+" "+c[1], func(t *testing.T) {
			s := setUp(t)
			s.system(c[0], c[1], "")
			s.contains(s.run(false), "no release for "+c[0])
			if _, err := os.Stat(filepath.Join(s.dir, "log")); err == nil {
				t.Error("it downloaded something")
			}
		})
	}
}

func TestPublic(t *testing.T) {
	s := setUp(t)
	s.without("gh")
	out := s.run(true)
	s.contains(out, "alias il='inloop'", "alias ilv=", "alias ilb=", "alias ill=")
	s.lacks(out, "Restart")
	if i, err := os.Stat(s.installed()); err != nil || i.Mode().Perm() != 0o755 {
		t.Errorf("the program is %v, %v", i, err)
	}
}

func TestPrivate(t *testing.T) {
	s := setUp(t)
	s.private()
	s.contains(s.run(true), "Installed inloop v2.0.0")
	s.env = []string{"INLOOP_VERSION=v1.0.0"}
	s.contains(s.run(true), "Installed inloop v1.0.0", "Restart any inloop")
}

func TestPrivateWithoutLogin(t *testing.T) {
	s := setUp(t)
	s.private()
	s.old()
	s.write("loggedout", "")
	s.contains(s.run(false), "404", "private", "please run: gh auth login")
	s.without("gh")
	s.contains(s.run(false), "404", "private", "https://cli.github.com")
	if got := s.read(s.installed()); got != "old" {
		t.Errorf("the old program is %q", got)
	}
}

func TestVersion(t *testing.T) {
	s := setUp(t)
	s.old()
	s.env = []string{"INLOOP_VERSION=v9.9.9"}
	s.contains(s.run(false), "v9.9.9", "no such release", "release not found")
	s.without("gh")
	s.contains(s.run(false), "v9.9.9", "no such release")
	for _, v := range []string{"0.3.0", "-x", "v1/../..", "v1 v2", "v"} {
		s.env = []string{"INLOOP_VERSION=" + v}
		s.contains(s.run(false), "must look like")
	}
	if got := s.read(s.installed()); got != "old" {
		t.Errorf("the old program is %q", got)
	}
	s.env = []string{"INLOOP_VERSION=v1.0.0"}
	s.contains(s.run(true), "Installed inloop v1.0.0", "Restart any inloop")
}

// GitHub has trouble, which says nothing about the release or the login.
func TestTrouble(t *testing.T) {
	for _, code := range []string{"429", "503"} {
		s := setUp(t)
		s.private()
		s.write("answer", code)
		s.contains(s.run(true), "Installed inloop v2.0.0") // through gh
		s.write("loggedout", "")
		for range 2 {
			out := s.run(false)
			s.contains(out, "GitHub answered "+code, "Try again later")
			s.lacks(out, "no such release", "run 'gh auth login'")
			if _, err := os.Stat(filepath.Join(s.bin, "gh")); err == nil {
				s.without("gh")
			}
		}
	}
}

func TestOffline(t *testing.T) {
	s := setUp(t)
	s.write("offline", "")
	s.contains(s.run(false), "Could not resolve host")
	s.lacks(s.read(filepath.Join(s.dir, "log")), "gh ")
}

// A later version compares revisions with show, and reads -r as review.
func TestAliasesFitTheVersion(t *testing.T) {
	s := setUp(t)
	const name = "inloop-linux-x86_64.tar.gz"
	version := func(help string) {
		a := archive(t, "#!/bin/sh\necho '"+help+"'\n")
		s.write("public/latest/download/"+name, a)
		s.write("public/latest/download/checksums.txt", fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(a)), name))
	}
	version("inloop shows the uncommitted changes") // as the help of v0.3.0 begins
	s.contains(s.run(true), "alias ilb='inloop -r main...HEAD'", "alias ill='inloop -r HEAD~1 HEAD'")
	version("inloop show REVISION")
	s.contains(s.run(true), "alias ilb='inloop show main...HEAD'", "alias ill='inloop show HEAD~1 HEAD'")
}

// Each of these downloads is bad, and must leave the old program alone.
func TestBadDownload(t *testing.T) {
	const name = "inloop-linux-x86_64.tar.gz"
	sum := func(a string) string { return fmt.Sprintf("%x  %s\n", sha256.Sum256([]byte(a)), name) }
	fails := archive(t, "#!/bin/sh\nexit 1\n")
	for what, c := range map[string]struct{ archive, sums, want string }{
		"wrong checksum":  {"other", sum("this"), "checksum of " + name + " is wrong"},
		"no checksum":     {"other", "00  another.tar.gz\n", "does not name"},
		"broken archive":  {"other", sum("other"), "could not be unpacked"},
		"does not start":  {fails, sum(fails), "does not start"},
		"empty checksums": {"other", "", "does not name"},
	} {
		t.Run(what, func(t *testing.T) {
			s := setUp(t)
			s.old()
			s.write("public/latest/download/"+name, c.archive)
			s.write("public/latest/download/checksums.txt", c.sums)
			s.contains(s.run(false), "Nothing was installed or changed", c.want)
			if got := s.read(s.installed()); got != "old" {
				t.Errorf("the old program is %q", got)
			}
		})
	}
}

func TestChecksumTools(t *testing.T) {
	for _, name := range []string{"sha256sum", "shasum"} {
		s := setUp(t)
		s.without(name)
		s.run(true)
	}
	s := setUp(t)
	s.without("sha256sum")
	s.without("shasum")
	s.contains(s.run(false), "needs sha256sum or shasum")
	if _, err := os.Stat(s.installed()); err == nil {
		t.Error("it installed a program that it could not check")
	}
}

func TestFolder(t *testing.T) {
	s := setUp(t)
	dir := filepath.Join(s.dir, "a folder", "bin")
	s.env = []string{"INLOOP_INSTALL_DIR=" + dir}
	s.contains(s.run(true), "as "+dir+"/inloop", `export PATH="`+dir+`:$PATH"`)
	if _, err := os.Stat(filepath.Join(dir, "inloop")); err != nil {
		t.Error(err)
	}

	s.write("file", "")
	s.env = []string{"INLOOP_INSTALL_DIR=" + filepath.Join(s.dir, "file")}
	s.contains(s.run(false), "could not be made", "INLOOP_INSTALL_DIR")

	s.write("taken/inloop/x", "")
	s.env = []string{"INLOOP_INSTALL_DIR=" + filepath.Join(s.dir, "taken")}
	s.contains(s.run(false), "is a folder")

	s.env = []string{"HOME="}
	s.contains(s.run(false), "HOME is not set")
}

func TestFolderThatCannotBeWritten(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write everywhere")
	}
	s := setUp(t)
	s.old()
	dir := filepath.Dir(s.installed())
	s.check(os.Chmod(dir, 0o555))
	defer os.Chmod(dir, 0o755)
	s.contains(s.run(false), "cannot be written to", "INLOOP_INSTALL_DIR")
	if got := s.read(s.installed()); got != "old" {
		t.Errorf("the old program is %q", got)
	}
}

func TestPath(t *testing.T) {
	s := setUp(t)
	dir := filepath.Dir(s.installed())
	s.contains(s.run(true), "is not in your PATH", `export PATH="`+dir+`:$PATH"`)

	s.env = []string{"PATH=" + s.bin + ":" + dir}
	s.lacks(s.run(true), "is not in your PATH", "Another inloop")

	s.command("inloop", "#!/bin/sh\n")
	s.contains(s.run(true), "Another inloop comes first in your PATH: "+s.bin+"/inloop")

	s.env = []string{"PATH=" + dir + ":" + s.bin}
	s.lacks(s.run(true), "is not in your PATH", "Another inloop")
}

func TestCutOff(t *testing.T) {
	s := setUp(t)
	script := s.script()
	last := strings.LastIndex(script, "\nmain")
	if last < 0 {
		t.Fatal("the last line does not call main")
	}
	for _, n := range []int{last, last * 3 / 4, last / 2, last / 4} {
		c, _ := s.start(script[:n])
		_ = c.Wait() // A script that breaks off in a function is an error, elsewhere it is not.
		s.tidy()
		for _, p := range []string{filepath.Join(s.dir, "log"), filepath.Join(s.home, ".local")} {
			if _, err := os.Stat(p); err == nil {
				t.Fatalf("the first %d bytes made %s", n, p)
			}
		}
	}
}

// Shells differ in what they do after a signal, so this tries all that are there.
func TestInterrupted(t *testing.T) {
	for _, shell := range []string{"sh", "dash", "bash"} {
		if _, err := exec.LookPath(shell); err != nil {
			continue
		}
		for _, sig := range []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP} {
			t.Run(shell+" "+sig.String(), func(t *testing.T) {
				if signal.Ignored(sig) {
					t.Skip("the signal is ignored here, as under nohup, and a shell cannot change that")
				}
				s := setUp(t)
				s.shell = shell
				s.old()
				s.write("hang", "")
				c, out := s.start(s.script())
				for end := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
					if _, err := os.Stat(filepath.Join(s.dir, "started")); err == nil {
						break
					}
					if time.Now().After(end) {
						_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
						_ = c.Wait()
						t.Fatalf("no download started:\n%s", out)
					}
				}
				// As Ctrl+C does, to all of its commands.
				s.check(syscall.Kill(-c.Process.Pid, sig))
				if err := c.Wait(); err == nil {
					t.Errorf("it ended well:\n%s", out)
				}
				s.tidy()
				if got := s.read(s.installed()); got != "old" {
					t.Errorf("the old program is %q", got)
				}
			})
		}
	}
}
