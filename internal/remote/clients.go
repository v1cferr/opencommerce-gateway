// Package remote serves the gateway to agents that are not on this machine:
// a few tools that only read, a credential for each client, limits, and a line
// in the log for each call. What a client may do is decided here, whatever its
// model was told.
package remote

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"github.com/v1cferr/opencommerce-gateway/internal/mcpserver"
)

// Client is who may use the gateway, and with which tools.
type Client struct {
	Name  string
	Tools []string
	hash  string // of its token, which is kept nowhere
}

func (c Client) line() string { return c.Name + " " + c.hash + " " + strings.Join(c.Tools, ",") }

// May says whether the client has a tool.
func (c Client) May(tool string) bool { return slices.Contains(c.Tools, tool) }

var (
	nameForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	hashForm = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func hashOf(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// parse reads a file of clients: a name, the SHA-256 of a token and the tools
// on each line.
func parse(text string) ([]Client, error) {
	var out []Client
	for i, line := range strings.Split(text, "\n") {
		if line = strings.TrimSpace(line); line == "" || line[0] == '#' {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 3 || !nameForm.MatchString(f[0]) || !hashForm.MatchString(f[1]) {
			return nil, fmt.Errorf("remote: line %d is not a name, a hash and tools", i+1)
		}
		c := Client{Name: f[0], hash: f[1], Tools: strings.Split(f[2], ",")}
		if err := known(c.Tools); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		if slices.ContainsFunc(out, func(x Client) bool { return x.Name == c.Name || x.hash == c.hash }) {
			return nil, fmt.Errorf("remote: line %d repeats a client", i+1)
		}
		out = append(out, c)
	}
	return out, nil
}

func known(tools []string) error {
	for _, t := range tools {
		if !slices.Contains(mcpserver.RemoteTools, t) {
			return fmt.Errorf("remote: %q is not a tool for outside clients", t)
		}
	}
	return nil
}

// maxFile bounds the file of clients.
const maxFile = 64 << 10

// Clients are those in a file. It is small, and read for each request: who is
// taken out of it is refused from the next one on, however it was changed.
type Clients struct{ path string }

// Open checks the file at path.
func Open(path string) (*Clients, error) {
	c := &Clients{path: path}
	_, err := c.List()
	return c, err
}

// List returns the clients. Without a file that can be read and is right there
// are none: a mistake in it closes the door.
func (c *Clients) List() ([]Client, error) {
	f, err := os.Open(c.path)
	if err != nil {
		return nil, errors.New("remote: the file of clients cannot be read")
	}
	defer func() { _ = f.Close() }()
	i, err := f.Stat()
	if err != nil || !i.Mode().IsRegular() || i.Size() > maxFile {
		return nil, errors.New("remote: the file of clients cannot be read, or is too long")
	}
	if i.Mode().Perm()&0o022 != 0 {
		return nil, errors.New("remote: others can write to the file of clients")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxFile))
	if err != nil {
		return nil, errors.New("remote: the file of clients cannot be read")
	}
	return parse(string(b))
}

// Who returns the client with this token.
func (c *Clients) Who(token string) (Client, bool) {
	if token == "" {
		return Client{}, false
	}
	list, err := c.List()
	if err != nil {
		return Client{}, false
	}
	// What is compared is a hash, so the time it takes tells nothing of a token.
	h := hashOf(token)
	i := slices.IndexFunc(list, func(x Client) bool { return x.hash == h })
	if i < 0 {
		return Client{}, false
	}
	return list[i], true
}

// Add gives name a new token, which it writes to tokenFile and nowhere else.
// Without tools it gets all that an outside client may have.
func Add(path, name, tokenFile string, tools []string) error {
	if !nameForm.MatchString(name) {
		return fmt.Errorf("remote: %q is not a name: use small letters, digits and hyphens, 32 at most", name)
	}
	if len(tools) == 0 {
		tools = mcpserver.RemoteTools
	}
	if err := known(tools); err != nil {
		return err
	}
	unlock, err := lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	list, err := readOr(path)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(list, func(c Client) bool { return c.Name == name }) {
		return fmt.Errorf("remote: there is a client called %s: remove it first", name)
	}
	var b [32]byte
	_, _ = rand.Read(b[:]) // never fails
	token := "ocgr_" + base64.RawURLEncoding.EncodeToString(b[:])
	f, err := os.OpenFile(tokenFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // G304: the operator chooses the file.
	if err != nil {
		return fmt.Errorf("remote: the token needs a new file: %w", err)
	}
	_, err = f.WriteString(token + "\n")
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return write(path, append(list, Client{Name: name, Tools: tools, hash: hashOf(token)}))
}

// Remove takes the access of name away.
func Remove(path, name string) error {
	unlock, err := lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	list, err := readOr(path)
	if err != nil {
		return err
	}
	n := len(list)
	if list = slices.DeleteFunc(list, func(c Client) bool { return c.Name == name }); len(list) == n {
		return fmt.Errorf("remote: there is no client called %s", name)
	}
	return write(path, list)
}

// lock keeps two commands from undoing each other's work. The file itself is
// replaced by each, so the lock is on another one, which stays.
func lock(path string) (unlock func(), err error) {
	f, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // G304: the operator chooses the file.
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil { //nolint:gosec // G115: a file descriptor fits.
		_ = f.Close()
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}

func readOr(path string) ([]Client, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator chooses the file.
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parse(string(b))
}

func write(path string, list []Client) error {
	var b strings.Builder
	b.WriteString("# Written by gateway remote. A name, the SHA-256 of its token, and its tools.\n")
	for _, c := range list {
		b.WriteString(c.line() + "\n")
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".clients-*") // mode 0600
	if err != nil {
		return err
	}
	_, err = f.WriteString(b.String())
	// The server may run as another user, who reads the file by its group.
	if i, e := os.Stat(path); e == nil {
		if s, ok := i.Sys().(*syscall.Stat_t); ok && os.Geteuid() == 0 {
			err = errors.Join(err, f.Chown(int(s.Uid), int(s.Gid)))
		}
		err = errors.Join(err, f.Chmod(i.Mode().Perm()&^0o022))
	}
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}
