package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/drpaneas/mtile/internal/language"
)

func aiOutput(t *testing.T, args ...string) string {
	t.Helper()
	var out strings.Builder
	if err := run(append([]string{"ai"}, args...), &out, io.Discard); err != nil {
		t.Fatalf("ai %v: %v", args, err)
	}
	return out.String()
}

func TestAIInitAndGuide(t *testing.T) {
	dir := t.TempDir()
	lintFile(t, dir, "project.json", "{}")
	guide := aiOutput(t, "guide")
	if guide == "" || guide != aiGameGuide || aiOutput(t, "guide", "rooms") != aiRoomGuide {
		t.Fatal("missing embedded guides")
	}
	for range 2 {
		aiOutput(t, "init", dir)
		for name, want := range map[string]string{"AGENTS.md": guide, "CLAUDE.md": "@AGENTS.md\n"} {
			if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != want {
				t.Fatalf("unexpected %s: %v", name, err)
			}
		}
	}
}

func TestAIInitRefusesUnsafeDestinations(t *testing.T) {
	for _, kind := range []string{"nonproject", "conflict", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			if kind != "nonproject" {
				lintFile(t, dir, "scenes.json", "{}")
			}
			path := filepath.Join(dir, "CLAUDE.md")
			switch kind {
			case "conflict":
				lintFile(t, dir, "CLAUDE.md", "user notes")
			case "symlink":
				target := lintFile(t, dir, "notes", "@AGENTS.md\n")
				if err := os.Symlink(filepath.Base(target), path); err != nil {
					t.Skip(err)
				}
			}
			if err := runAI([]string{"init", dir}, io.Discard); err == nil {
				t.Fatal("expected refusal")
			}
			if _, err := os.Lstat(filepath.Join(dir, "AGENTS.md")); !os.IsNotExist(err) {
				t.Fatal("partial install")
			}
			if kind == "conflict" {
				if data, _ := os.ReadFile(path); string(data) != "user notes" {
					t.Fatal("changed existing instructions")
				}
			}
		})
	}
}

func TestAIAPI(t *testing.T) {
	names := "\n" + aiOutput(t, "api")
	for _, entry := range language.Complete("") {
		if !strings.Contains(names, "\n"+entry.Name+"\n") {
			t.Fatalf("missing builtin %s", entry.Name)
		}
	}
	entry, ok := language.Lookup("print")
	if !ok || aiOutput(t, "api", "print") != entry.Markdown()+"\n" ||
		aiOutput(t, "api", "mtile_room_at") != aiRoomGuide {
		t.Fatal("missing help for builtin or generated room helper")
	}
}

func TestAIInvalidArguments(t *testing.T) {
	for args, want := range map[string]string{
		"api nonexistent": "no builtin", "guide unknown": "unknown guide", "init -force": "invalid arguments",
		"check": "unknown ai command",
	} {
		err := runAI(strings.Fields(args), io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ai %s: expected %q, got %v", args, want, err)
		}
	}
}
