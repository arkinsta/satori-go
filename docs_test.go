// SPDX-License-Identifier: MPL-2.0

package satori_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/arkinsta/satori-go/templates"
)

// TestSkill runs the programs in the docs for agents, and checks the list of
// templates in them.
func TestSkill(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	programs := 0
	for _, name := range []string{"README.md", "skills/satori-go/SKILL.md", "skills/satori-go/templates.md"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile("(?s)```go\n(.*?)```").FindAllSubmatch(data, -1) {
			// The README also has parts of programs.
			if name == "README.md" && !strings.HasPrefix(string(m[1]), "package main") {
				continue
			}
			programs++
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				temp := t.TempDir()
				file, bin := filepath.Join(temp, "main.go"), filepath.Join(temp, "program.exe")
				if err := os.WriteFile(file, m[1], 0o644); err != nil {
					t.Fatal(err)
				}
				build := exec.Command("go", "build", "-o", bin, file)
				build.Dir = dir
				if out, err := build.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				run := exec.Command(bin)
				run.Dir = temp
				// The programs print warnings.
				if out, err := run.CombinedOutput(); err != nil || len(out) > 0 {
					t.Fatalf("%v: %s", err, out)
				}
				if _, err := os.Stat(filepath.Join(temp, "card.png")); err != nil {
					t.Error(err)
				}
			})
		}
	}
	if programs != 4 {
		t.Errorf("%d programs", programs)
	}

	list, err := os.ReadFile("skills/satori-go/templates.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range templates.All() {
		row := "| `" + strings.ToUpper(d.Name[:1]) + d.Name[1:] + "` | " + d.Description + " | " + strings.Join(d.Fields, ", ") + " |\n"
		if !strings.Contains(string(list), row) {
			t.Errorf("templates.md lacks %s", row)
		}
	}
}
