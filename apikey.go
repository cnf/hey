package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

// maxKeyFile caps how much of an API key file is read; keys are short.
const maxKeyFile = 16 * 1024

// apiKey returns the bearer token to send, or "" for none (the local Arbiter
// needs none). HEY_API_KEY holds the token itself; HEY_API_KEY_FILE names a
// file that holds it, which keeps it out of the environment, kitty.conf and
// the Nix store. Setting both is an error, so it is never unclear which wins.
func apiKey(getenv func(string) string, readFile func(string) ([]byte, error)) (string, error) {
	key, path := getenv("HEY_API_KEY"), getenv("HEY_API_KEY_FILE")
	switch {
	case key != "" && path != "":
		return "", errors.New("set HEY_API_KEY or HEY_API_KEY_FILE, not both")
	case key != "":
		return checkKey(strings.TrimSpace(key), "HEY_API_KEY")
	case path != "":
		b, err := readFile(path)
		if err != nil {
			return "", fmt.Errorf("reading HEY_API_KEY_FILE: %w", err)
		}
		if len(b) > maxKeyFile {
			return "", fmt.Errorf("HEY_API_KEY_FILE %s is larger than %d bytes; it should hold only the token", path, maxKeyFile)
		}
		return checkKey(strings.TrimSpace(string(b)), "HEY_API_KEY_FILE "+path)
	}
	return "", nil
}

// insecureKeyURL reports why sending a token to rawURL would expose it: plain
// http to a host other than this machine. "" means it's fine.
func insecureKeyURL(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" {
		return ""
	}
	host := u.Hostname()
	if host == "localhost" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return ""
	}
	return fmt.Sprintf("the API key is sent unencrypted to %s over http; use https", host)
}

// checkKey rejects tokens that can't go in a header: an empty file, or
// whitespace or control characters inside the token. The error never
// includes the token.
func checkKey(key, from string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("%s is empty", from)
	}
	for _, r := range key {
		if r <= ' ' || r == 0x7f {
			return "", fmt.Errorf("%s contains whitespace or control characters; it should hold only the token", from)
		}
	}
	return key, nil
}

// readKeyFile reads an API key file, warning when other users can read it.
func readKeyFile(path string) ([]byte, error) {
	if st, err := os.Stat(path); err == nil && st.Mode().Perm()&0o077 != 0 {
		fmt.Fprintf(os.Stderr, "hey: warning: %s is readable by other users (mode %04o); chmod 600 it\n", path, st.Mode().Perm())
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, maxKeyFile+1)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return nil, err
	}
	return buf[:n], nil
}
