// all runs every test of inloop, for "make test" and "make race".
//
// The tests of internal/view and internal/git take most of the time, and mostly wait
// for git commands. They set environment variables, so they cannot run side by side
// in one process. This starts a process for each test instead, several at a time,
// while go test runs the other packages. The tests that measure how quick inloop is run
// at the end, one by one, so that the others do not slow them down.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	view  = "github.com/psurti/inloop/internal/view"
	limit = "10m" // for one test, as go test has for a package
)

var (
	split = []string{view, "github.com/psurti/inloop/internal/git"}                                        // these get a process for each test
	quick = []string{"github.com/psurti/inloop/internal/page", "github.com/psurti/inloop/internal/colour"} // these measure time too
	// The longest tests of internal/view start first, so that none of them is left over at the end.
	long = []string{"TestAnything0", "TestAnything1", "TestAnything2", "TestAnything3", "TestAnything4", "TestSendTrouble", "TestWriteTwice"}
	// These tests of internal/view fail if inloop is slow.
	timed = []string{"TestLargePage", "TestReadingIsQuick", "TestLongLineWithATab", "TestLargeConflict", "TestReviewHangs", "TestBlameEndsWithInloop", "TestFilterSpeed"}
)

// test is one test of a package in split.
type test struct{ pkg, folder, program, name string }

func main() {
	race := flag.Bool("race", false, "use the race detector")
	jobs := flag.Int("jobs", max(2, runtime.NumCPU()*2/3), "how many tests run at once, beside those of go test")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *race, max(1, *jobs)); err != nil {
		fmt.Fprintln(os.Stderr, "FAIL:", err)
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context, race bool, jobs int) error {
	goTest := []string{"test"}
	if race {
		goTest = append(goTest, "-race")
	}
	out, err := output(ctx, "go", "list", "-f", "{{.ImportPath}} {{.Dir}}", "./...")
	if err != nil {
		return err
	}
	folders := map[string]string{}
	var others []string
	for l := range strings.Lines(out) {
		p, dir, _ := strings.Cut(strings.TrimSpace(l), " ")
		folders[p] = dir
		if !slices.Contains(split, p) && !slices.Contains(quick, p) {
			others = append(others, p)
		}
	}
	for _, p := range slices.Concat(split, quick) {
		if folders[p] == "" {
			return fmt.Errorf("there is no package %s. Correct the lists in test/all", p)
		}
	}

	tmp, err := os.MkdirTemp("", "inloop-tests-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	var first, last []test
	for _, p := range split {
		program := filepath.Join(tmp, path.Base(p)+".test")
		if _, err := output(ctx, "go", slices.Concat(goTest, []string{"-c", "-o", program, p})...); err != nil {
			return err
		}
		names, err := list(ctx, p, program, folders[p])
		if err != nil {
			return err
		}
		for _, name := range names {
			t := test{p, folders[p], program, name}
			if p == view && slices.Contains(timed, name) {
				last = append(last, t)
			} else {
				first = append(first, t)
			}
		}
	}

	var (
		wg     sync.WaitGroup
		mu     sync.Mutex // for what follows, and the output of tests
		failed []string
		took   = map[string]time.Duration{}
	)
	fail := func(what string) {
		mu.Lock()
		defer mu.Unlock()
		failed = append(failed, what)
	}
	one := func(t test) {
		began := time.Now()
		c := command(ctx, t.program, "-test.run", "^"+t.name+"$", "-test.timeout", limit)
		c.Dir = t.folder
		b, err := c.CombinedOutput()
		mu.Lock()
		took[t.pkg] += time.Since(began)
		if err != nil && ctx.Err() == nil {
			fmt.Printf("%s\n%s %s: %v\n", bytes.TrimSpace(b), t.pkg, t.name, err)
		}
		mu.Unlock()
		if err != nil {
			fail(t.name)
		}
	}
	packages := func(ps []string) {
		c := command(ctx, "go", slices.Concat(goTest, ps)...)
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		if c.Run() != nil {
			fail("a package above")
		}
	}

	wg.Go(func() { packages(others) })
	queue := make(chan test)
	for range jobs {
		wg.Go(func() {
			for t := range queue {
				one(t)
			}
		})
	}
	for _, t := range first {
		queue <- t
	}
	close(queue)
	wg.Wait()
	packages(quick)
	for _, t := range last {
		one(t)
	}

	if ctx.Err() != nil {
		return errors.New("stopped")
	}
	for _, p := range split {
		n := 0
		for _, t := range slices.Concat(first, last) {
			if t.pkg == p {
				n++
			}
		}
		fmt.Printf("ran \t%s\t%d tests, %.0fs in all, %d at a time\n", p, n, took[p].Seconds(), jobs)
	}
	if len(failed) > 0 {
		return errors.New(strings.Join(failed, ", "))
	}
	return nil
}

// list gives the names of the tests in a program, the long ones first.
func list(ctx context.Context, pkg, program, folder string) ([]string, error) {
	c := command(ctx, program, "-test.list", "^(Test|Example|Fuzz)")
	c.Dir = folder
	b, err := c.Output()
	if err != nil {
		return nil, fmt.Errorf("listing the tests of %s: %w", pkg, err)
	}
	all := strings.Fields(string(b))
	if len(all) == 0 {
		return nil, fmt.Errorf("%s has no tests", pkg)
	}
	if pkg != view {
		return all, nil
	}
	for _, name := range slices.Concat(long, timed) {
		if !slices.Contains(all, name) {
			return nil, fmt.Errorf("%s has no %s. Correct the lists in test/all", pkg, name)
		}
	}
	return slices.Concat(long, slices.DeleteFunc(all, func(name string) bool { return slices.Contains(long, name) })), nil
}

// command is stopped gently, so that a test can end its own commands.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	c.Cancel = func() error { return c.Process.Signal(os.Interrupt) }
	c.WaitDelay = 5 * time.Second
	return c
}

func output(ctx context.Context, name string, args ...string) (string, error) {
	c := command(ctx, name, args...)
	c.Stderr = os.Stderr
	b, err := c.Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, args[0], err)
	}
	return string(b), nil
}
