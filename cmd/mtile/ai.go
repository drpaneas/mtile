package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/drpaneas/mtile/internal/language"
)

//go:embed guides/game.md
var aiGameGuide string

//go:embed guides/rooms.md
var aiRoomGuide string

const aiUsage = `mtile ai init [project-dir]   Install AGENTS.md and CLAUDE.md in an existing game
mtile ai guide [rooms]        Print the instructions or a two-room example
mtile ai api [name]           List Lua builtins or show help for one

The directory defaults to the current folder. For groups use the folder with
scenes.json. These commands run locally and do not call an AI service.`

func runAI(args []string, out io.Writer) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		_, err := fmt.Fprintln(out, aiUsage)
		return err
	}
	action := args[0]
	if action != "init" && action != "guide" && action != "api" {
		return fmt.Errorf("unknown ai command %q. See mtile ai -h", action)
	}
	if len(args) == 2 && (args[1] == "-h" || args[1] == "--help") {
		_, err := fmt.Fprintln(out, aiUsage)
		return err
	}
	if len(args) > 2 ||
		(len(args) == 2 && (args[1] == "" || strings.HasPrefix(args[1], "-"))) {
		return fmt.Errorf("invalid arguments for ai %s. See mtile ai -h", action)
	}
	switch action {
	case "guide":
		if len(args) == 2 {
			if args[1] != "rooms" {
				return fmt.Errorf("unknown guide %q. See mtile ai -h", args[1])
			}
			_, err := io.WriteString(out, aiRoomGuide)
			return err
		}
		_, err := io.WriteString(out, aiGameGuide)
		return err
	case "api":
		if len(args) == 1 {
			for _, entry := range language.Complete("") {
				if _, err := fmt.Fprintln(out, entry.Name); err != nil {
					return err
				}
			}
			return nil
		}
		entry, ok := language.Lookup(args[1])
		if !ok {
			switch args[1] {
			case "mtile_map_objects", "mtile_preview_room", "mtile_room_at", "mtile_room_object_index", "mtile_map_object_at":
				_, err := io.WriteString(out, aiRoomGuide)
				return err
			}
			return fmt.Errorf("no builtin %q in this mTile version. See mtile ai api for names", args[1])
		}
		_, err := fmt.Fprintln(out, entry.Markdown())
		return err
	}
	dir := "."
	if len(args) == 2 {
		dir = args[1]
	}
	return installAIGuide(dir, out)
}

func installAIGuide(dir string, out io.Writer) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	isGame := false
	for _, marker := range []string{"scenes.json", "project.json", "assets/spritesheet.json"} {
		if info, err := root.Stat(marker); err == nil && info.Mode().IsRegular() {
			isGame = true
			break
		}
	}
	if !isGame {
		return fmt.Errorf("%q has no mTile project or group. Create a game with mtile new or read mtile ai guide", dir)
	}

	// Check both paths before creating either. O_EXCL also protects files
	// created after this check, including symlinks.
	type instruction struct{ name, text string }
	var missing []instruction
	for _, file := range []instruction{{"AGENTS.md", aiGameGuide}, {"CLAUDE.md", "@AGENTS.md\n"}} {
		info, err := root.Lstat(file.name)
		switch {
		case errors.Is(err, os.ErrNotExist):
			missing = append(missing, file)
		case err != nil:
			return err
		default:
			if info.Mode().IsRegular() && info.Size() == int64(len(file.text)) {
				data, err := root.ReadFile(file.name)
				if err != nil {
					return err
				}
				if string(data) == file.text {
					continue
				}
			}
			return fmt.Errorf("keeping existing %s. Use mtile ai guide to review and merge the instructions", filepath.Join(dir, file.name))
		}
	}
	var created []string
	for _, file := range missing {
		f, err := root.OpenFile(file.name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err == nil {
			created = append(created, file.name)
			_, err = f.WriteString(file.text)
			err = errors.Join(err, f.Close())
		}
		if err != nil {
			for _, name := range created {
				err = errors.Join(err, root.Remove(name))
			}
			return err
		}
	}
	_, err = fmt.Fprintf(out, "AGENTS.md and CLAUDE.md are ready in %s\n", dir)
	return err
}
