// Command checklicenses checks the licences of the Go modules linked into the tracker and writes their licence
// texts to THIRD_PARTY_LICENSES.txt, which is shipped with the binaries and the container image.
//
//	go run ./scripts/checklicenses          check, and fail if THIRD_PARTY_LICENSES.txt is out of date
//	go run ./scripts/checklicenses -write   check and rewrite THIRD_PARTY_LICENSES.txt
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type module struct {
	Path    string
	Version string
	Dir     string
	Main    bool
}

type pkg struct {
	Module *module
}

// allowed are the licences that let the tracker be distributed under MIT. Each is recognised by a phrase of its
// text.
var allowed = []struct {
	name   string
	phrase *regexp.Regexp
}{
	{"Apache-2.0", regexp.MustCompile(`Apache License,?\s+Version 2\.0`)},
	{"BSD-3-Clause", regexp.MustCompile(`Neither the names? of .* nor the names of\s+(its|their|the)\s+contributors`)},
	{"BSD-2-Clause", regexp.MustCompile(`Redistributions in binary form must reproduce the above copyright`)},
	{"MIT", regexp.MustCompile(`Permission is hereby granted, free of charge`)},
	{"ISC", regexp.MustCompile(`Permission to use, copy, modify, and(/or)? distribute this software for any`)},
}

const output = "THIRD_PARTY_LICENSES.txt"

func main() {
	write := flag.Bool("write", false, "rewrite "+output)
	flag.Parse()
	out, err := exec.Command("go", "list", "-deps", "-json", "./cmd/document-expiry-tracker").Output()
	if err != nil {
		fail("go list: %v", err)
	}
	mods := map[string]module{}
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p pkg
		if err := dec.Decode(&p); err != nil {
			fail("go list output: %v", err)
		}
		if p.Module != nil && !p.Module.Main {
			mods[p.Module.Path] = *p.Module
		}
	}
	paths := make([]string, 0, len(mods))
	for p := range mods {
		paths = append(paths, p)
	}
	sort.Strings(paths)

	var notice strings.Builder
	notice.WriteString("Document Expiry Tracker includes the following third-party software. Their licences follow.\n")
	notice.WriteString("The web interface also includes htmx (0BSD) and Pico CSS (MIT); their licences are in\n")
	notice.WriteString("internal/web/static/vendor/ and are served with the files.\n")
	bad := false
	for _, p := range paths {
		m := mods[p]
		file, text := licenceFile(m.Dir)
		name := classify(text)
		if name == "" {
			bad = true
			fmt.Printf("%-40s %-38s UNKNOWN (%s)\n", m.Path, m.Version, file)
			continue
		}
		fmt.Printf("%-40s %-38s %s\n", m.Path, m.Version, name)
		fmt.Fprintf(&notice, "\n%s\n%s %s (%s)\n%s\n\n%s\n", strings.Repeat("=", 78), m.Path, m.Version, name,
			strings.Repeat("=", 78), clean(text))
		// Licences of code that the module itself includes (SQLite, parts of Go, ...).
		extra, _ := filepath.Glob(filepath.Join(m.Dir, "LICENSE-*"))
		sort.Strings(extra)
		for _, f := range extra {
			b, err := os.ReadFile(f)
			if err != nil {
				fail("%v", err)
			}
			fmt.Fprintf(&notice, "\n--- %s: %s ---\n\n%s\n", m.Path, filepath.Base(f), clean(string(b)))
		}
	}
	if bad {
		fail("some licences are not on the allowed list")
	}
	if *write {
		if err := os.WriteFile(output, []byte(notice.String()), 0o644); err != nil {
			fail("%v", err)
		}
		fmt.Println("wrote", output)
		return
	}
	current, _ := os.ReadFile(output)
	if string(current) != notice.String() {
		fail("%s is out of date: run go run ./scripts/checklicenses -write", output)
	}
	fmt.Println(output, "is up to date")
}

func licenceFile(dir string) (string, string) {
	for _, name := range []string{"LICENSE", "LICENSE.txt", "LICENSE.md", "LICENCE", "COPYING", "LICENSE-MIT"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err == nil {
			return name, string(b)
		}
	}
	return "no licence file", ""
}

func classify(text string) string {
	flat := strings.Join(strings.Fields(text), " ")
	for _, a := range allowed {
		if a.phrase.MatchString(flat) {
			return a.name
		}
	}
	return ""
}

func clean(s string) string { return strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n")) }

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
