package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"
)

const mask = "[afv:hidden]"

// buildEnv layers base, env files and -e pairs, then resolves references. Like `op run`, it
// resolves op:// values wherever they come from; a -e value is always a reference.
func buildEnv(s *store, base, files, pairs []string, now time.Time) (env, secrets []string, err error) {
	values, order := map[string]string{}, []string{}
	put := func(name, value string) {
		if _, ok := values[name]; !ok {
			order = append(order, name)
		}
		values[name] = value
	}
	for _, kv := range base {
		if name, value, ok := strings.Cut(kv, "="); ok {
			put(name, value)
		}
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			return nil, nil, fail(exitUsage, "%v", err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if line == "" || line[0] == '#' {
				continue
			}
			name, value, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
			name, value = strings.TrimSpace(name), strings.TrimSpace(value)
			if !ok || name == "" {
				return nil, nil, fail(exitUsage, "%s:%d: expected NAME=VALUE", file, i+1)
			}
			if n := len(value); n >= 2 && (value[0] == '"' || value[0] == '\'') && value[n-1] == value[0] {
				value = value[1 : n-1]
			}
			put(name, value)
		}
	}
	for _, kv := range pairs {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || name == "" || value == "" {
			return nil, nil, fail(exitUsage, "-e expects NAME=REF")
		}
		put(name, value)
	}
	explicit := map[string]bool{}
	for _, kv := range pairs {
		name, _, _ := strings.Cut(kv, "=")
		explicit[name] = true
	}
	for _, name := range order {
		value := values[name]
		if explicit[name] || strings.HasPrefix(value, "op://") {
			if value, err = s.resolve(value, now); err != nil {
				return nil, nil, err
			}
			if strings.ContainsRune(value, 0) {
				return nil, nil, fail(exitFailure, "the value for %s cannot be put in the environment", name)
			}
			secrets = append(secrets, value)
		}
		env = append(env, name+"="+value)
	}
	return env, secrets, nil
}

// execute runs argv. On a terminal it becomes the command; otherwise it stays in between and
// replaces every secret in the output, so that logs and agents never see one.
func execute(argv, env, secrets []string, noMask bool, stdout, stderr io.Writer) (int, error) {
	path, err := exec.LookPath(argv[0])
	if err != nil {
		return 0, fail(127, "%v", err)
	}
	if noMask || term.IsTerminal(int(os.Stdout.Fd())) && term.IsTerminal(int(os.Stderr.Fd())) {
		return 0, syscall.Exec(path, argv, env)
	}
	out, errOut := newMasker(stdout, secrets), newMasker(stderr, secrets)
	cmd := &exec.Cmd{Path: path, Args: argv, Env: env, Stdin: os.Stdin, Stdout: out, Stderr: errOut}
	signals := make(chan os.Signal, 4)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)
	if err := cmd.Start(); err != nil {
		return 0, fail(126, "%v", err)
	}
	go func() {
		for sig := range signals {
			if sig != syscall.SIGINT { // Ctrl-C already reaches the whole process group
				cmd.Process.Signal(sig)
			}
		}
	}()
	err = cmd.Wait()
	out.flush()
	errOut.flush()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if ws := exit.Sys().(syscall.WaitStatus); ws.Signaled() {
			return 128 + int(ws.Signal()), nil
		}
		return exit.ExitCode(), nil
	}
	return 0, err
}

// masker replaces secrets in a stream. It holds back only bytes that may begin a secret.
type masker struct {
	w       io.Writer
	secrets [][]byte
	held    []byte
}

func newMasker(w io.Writer, secrets []string) *masker {
	m := &masker{w: w}
	add := func(s string) {
		if len(s) >= 4 && !slices.ContainsFunc(m.secrets, func(b []byte) bool { return string(b) == s }) {
			m.secrets = append(m.secrets, []byte(s))
		}
	}
	for _, s := range secrets {
		add(s)
		if strings.Contains(s, "\n") { // a tool may print a key line by line
			for _, line := range strings.Split(s, "\n") {
				if len(line) >= 16 {
					add(line)
				}
			}
		}
	}
	slices.SortStableFunc(m.secrets, func(a, b []byte) int { return len(b) - len(a) })
	return m
}

func (m *masker) Write(p []byte) (int, error) {
	m.held = append(m.held, p...)
	return len(p), m.emit(false)
}

func (m *masker) flush() { m.emit(true) }

func (m *masker) emit(final bool) error {
	var out []byte
	i := 0
scan:
	for i < len(m.held) {
		rest := m.held[i:]
		for _, s := range m.secrets { // longest first
			if bytes.HasPrefix(rest, s) {
				out = append(out, mask...)
				i += len(s)
				continue scan
			}
			if !final && len(rest) < len(s) && bytes.HasPrefix(s, rest) {
				break scan
			}
		}
		out = append(out, rest[0])
		i++
	}
	m.held = append([]byte(nil), m.held[i:]...)
	if len(out) == 0 {
		return nil
	}
	_, err := m.w.Write(out)
	return err
}
