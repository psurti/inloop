package github

import (
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Address names a project on the web, and perhaps one of its pull requests.
type Address struct {
	Host, Owner, Name string
	Number            int // 0 for the whole project
}

var (
	errAddress = errors.New("review takes only the address of a project or a pull request, such as https://github.com/owner/name")
	word       = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]*$`)
	host       = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]+)?$`)
)

// ParseAddress reads what a browser shows for a project or a pull request.
func ParseAddress(s string) (a Address, err error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return a, errAddress
	}
	p := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(p) < 2 {
		return a, errAddress
	}
	a = Address{Host: strings.ToLower(u.Host), Owner: p[0], Name: strings.TrimSuffix(p[1], ".git")}
	for _, w := range []string{a.Owner, a.Name} { // they become arguments and folders
		if !word.MatchString(w) || w == "." || w == ".." {
			return Address{}, errAddress
		}
	}
	rest := p[2:]
	switch {
	case !host.MatchString(a.Host):
		return Address{}, errAddress
	case len(rest) == 0, len(rest) == 1 && rest[0] == "pulls":
		return a, nil
	case len(rest) >= 2 && rest[0] == "pull" && strings.Trim(rest[1], "0123456789") == "":
		if a.Number, err = strconv.Atoi(rest[1]); err == nil && a.Number > 0 {
			return a, nil
		}
	}
	return Address{}, errAddress
}

// Project is the name that gh and Pull.Project use.
func (a Address) Project() string { return a.Host + "/" + a.Owner + "/" + a.Name }

// URL is the address of the project, without the pull request.
func (a Address) URL() string { return "https://" + a.Project() }
