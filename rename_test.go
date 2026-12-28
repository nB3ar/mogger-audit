package main

import (
	"go/scanner"
	"go/token"
	"os"
	"strings"
	"testing"
)

// ClavAI is called Mogbot since 2.7.5. No text in the app may still say ClavAI, except
// the add-on's ClavAIFeed file and variable, and the check for problems saved by older versions.
func TestTextSaysMogbot(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(e.Name())
		if err != nil {
			t.Fatal(err)
		}
		fs := token.NewFileSet()
		file := fs.AddFile(e.Name(), -1, len(src))
		var s scanner.Scanner
		s.Init(file, src, nil, 0)
		for {
			pos, tok, lit := s.Scan()
			if tok == token.EOF {
				break
			}
			if tok != token.STRING || lit == `"can't reach ClavAI"` {
				continue
			}
			if strings.Contains(strings.ToLower(strings.ReplaceAll(lit, "ClavAIFeed", "")), "clavai") {
				t.Errorf("%s still says ClavAI: %s", fs.Position(pos), lit)
			}
		}
	}
}
