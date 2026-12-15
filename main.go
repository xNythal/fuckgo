package main

import (
	"bufio"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

type Request struct {
	Command string `json:"command"`
	Stderr  string `json:"stderr"`
	Status  int    `json:"status"`
	Shell   string `json:"shell"`
	CWD     string `json:"cwd"`
	OS      string `json:"os"`
}

var destructive = regexp.MustCompile(`(?i)(^|[;&|]\s*)(rm\s+(-[a-z]*r[a-z]*|--recursive)|mkfs\b|dd\s+|shred\b|:\(\)\s*\{|shutdown\b|reboot\b|>(>|\s|/)|git\s+reset\s+--hard|git\s+clean\s+-[a-z]*f|drop\s+(database|table)|truncate\s+table)`)
var sudo = regexp.MustCompile(`(?i)(^|[;&|]\s*)sudo\b`)

//go:embed fuckgo.zsh
var zshIntegration string

const red = "\033[31m"
const reset = "\033[0m"

func main() {
	command := flag.String("command", "", "the command that failed")
	status := flag.Int("status", 1, "exit status of the failed command")
	shell := flag.String("shell", "", "calling shell")
	shellInit := flag.String("shell-init", "", "print shell integration")
	stderr := flag.String("stderr", "", "stderr from the failed command")
	jsonIn := flag.Bool("json", false, "read a correction request from stdin")
	flag.Parse()
	if *shellInit != "" {
		if *shellInit != "zsh" {
			fatal(fmt.Errorf("unsupported shell: %s", *shellInit))
		}
		fmt.Print(zshIntegration)
		return
	}

	req := Request{Command: *command, Stderr: *stderr, Status: *status, Shell: *shell, CWD: must(os.Getwd()), OS: runtime.GOOS}
	if *jsonIn {
		if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
			fatal(err)
		}
	}
	if strings.TrimSpace(req.Command) == "" {
		fatal(errors.New("no failed command supplied; use the shell integration or --command"))
	}

	fix, err := suggest(req)
	if err != nil {
		fatal(err)
	}
	fix = strings.TrimSpace(fix)
	if fix == "" {
		if req.Shell != "" {
			fmt.Fprintf(os.Stderr, "%sI don't give a fuck.%s\n", red, reset)
		} else {
			fmt.Printf("%sI don't give a fuck.%s\n", red, reset)
		}
		return
	}

	if req.Shell != "" {
		// Shell adapters capture stdout so they can execute the suggestion in
		// the current shell. Show it on the terminal first, before any prompt.
		fmt.Fprintf(os.Stderr, "suggestion: %s\n", fix)
	} else {
		fmt.Printf("suggestion: %s\n", fix)
	}
	if sudo.MatchString(fix) || destructive.MatchString(fix) {
		if sudo.MatchString(fix) {
			fmt.Fprintln(os.Stderr, "fuckgo: this command requires elevated permissions")
		} else {
			fmt.Fprintln(os.Stderr, "fuckgo: this command may be destructive")
		}
		if !confirm("Run it? [y/N] ") {
			fmt.Fprintf(os.Stderr, "%sFuck this command anyways.%s\n", red, reset)
			return
		}
	}
	// Shell adapters execute the accepted suggestion in the interactive shell
	// so aliases, functions, builtins, and directory changes are preserved.
	if req.Shell != "" {
		fmt.Printf("suggestion: %s\n", fix)
		return
	}
	cmd := exec.Command("sh", "-c", fix)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		os.Exit(exitCode(err))
	}
}

func suggest(r Request) (string, error) {
	return localSuggestion(r), nil
}

func localSuggestion(r Request) string {
	parts := strings.Fields(strings.TrimSpace(r.Command))
	if len(parts) == 0 {
		return ""
	}
	best := r.Command
	bestScore := 0
	if !strings.ContainsAny(parts[0], "/\\") {
		if candidate, score := nearestExecutable(parts[0]); score > bestScore {
			if candidate != parts[0] {
				parts[0], bestScore = candidate, score
				best = strings.Join(parts, " ")
			}
		}
	}
	for i := 1; i < len(parts); i++ {
		candidate, score := nearestPath(parts[i], r.CWD)
		if score > bestScore {
			parts[i], bestScore = candidate, score
			best = strings.Join(parts, " ")
		}
	}
	// Apply one correction per invocation. If the command or one of its paths
	// changed, let the next `fuck` handle a separate sudo requirement.
	if bestScore > 0 {
		return best
	}
	// Package-manager mutations normally require elevation.
	if (needsElevation(parts) || permissionFailure(r.Stderr, r.Status) || systemPathFailure(parts, r.Status)) && !sudo.MatchString(r.Command) {
		return "sudo " + strings.Join(parts, " ")
	}
	if bestScore == 0 {
		return ""
	}
	return best
}

func systemPathFailure(parts []string, status int) bool {
	if status == 0 {
		return false
	}
	for _, part := range parts[1:] {
		path := strings.Trim(part, "'\"")
		if strings.HasPrefix(path, "/etc/") || strings.HasPrefix(path, "/usr/") || strings.HasPrefix(path, "/var/") || strings.HasPrefix(path, "/opt/") {
			return true
		}
	}
	return false
}

func permissionFailure(stderr string, status int) bool {
	if status == 126 || status == 13 {
		return true
	}
	s := strings.ToLower(stderr)
	for _, phrase := range []string{"requires superuser", "superuser privileges", "permission denied", "operation not permitted", "must be root", "need to be root", "not permitted"} {
		if strings.Contains(s, phrase) {
			return true
		}
	}
	return false
}

func needsElevation(parts []string) bool {
	if len(parts) < 2 {
		return false
	}
	// Do not maintain a catalogue of privileged programs. Instead, use the
	// operation's intent: an installed executable that failed while performing
	// a system-changing verb is a strong elevation candidate.
	if _, err := exec.LookPath(parts[0]); err != nil {
		return false
	}
	mutations := map[string]bool{"install": true, "remove": true, "erase": true, "update": true, "upgrade": true, "dist-upgrade": true, "autoremove": true, "clean": true, "makecache": true}
	for _, part := range parts[1:] {
		if mutations[strings.TrimLeft(part, "-")] {
			return true
		}
	}
	return false
}

type candidate struct {
	value string
	score int
}

func nearestExecutable(word string) (string, int) {
	// Never fuzzy-replace a command that already resolves exactly. This is
	// especially important for short names such as cat, where unrelated
	// executables can otherwise win on edit-distance ties.
	if _, err := exec.LookPath(word); err == nil {
		return word, 0
	}
	var candidates []string
	for _, dir := range strings.Split(os.Getenv("PATH"), string(os.PathListSeparator)) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			info, err := os.Stat(filepath.Join(dir, entry.Name()))
			if err == nil && !entry.IsDir() && info.Mode().Perm()&0111 != 0 {
				candidates = append(candidates, entry.Name())
			}
		}
	}
	return rank(word, candidates)
}

func nearestPath(word, cwd string) (string, int) {
	clean := strings.Trim(word, "'\"")
	base, prefix := clean, ""
	if slash := strings.LastIndex(clean, "/"); slash >= 0 {
		prefix, base = clean[:slash+1], clean[slash+1:]
	}
	dir := prefix
	if dir == "" {
		dir = "."
	}
	if !strings.HasPrefix(dir, "/") {
		dir = cwd + "/" + dir
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", 0
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	value, score := rank(base, names)
	if score == 0 || value == base {
		return "", 0
	}
	return prefix + value, score
}

func rank(input string, values []string) (string, int) {
	var ranked []candidate
	for _, value := range values {
		d := distance(strings.ToLower(input), strings.ToLower(value))
		maxLen := len(input)
		if len(value) > maxLen {
			maxLen = len(value)
		}
		if maxLen == 0 || d > 3 || d*100/maxLen > 70 {
			continue
		}
		score := (maxLen-d)*1000/maxLen + 100/len(value)
		// Prefer a neighboring-letter swap over replacing a letter with a
		// different one when both corrections have the same edit distance.
		if adjacentSwap(input, value) {
			score += 50
		}
		ranked = append(ranked, candidate{value, score})
	}
	if len(ranked) == 0 {
		return "", 0
	}
	sort.Slice(ranked, func(i, j int) bool { return ranked[i].score > ranked[j].score })
	return ranked[0].value, ranked[0].score
}

func adjacentSwap(a, b string) bool {
	if len(a) != len(b) || a == b {
		return false
	}
	diff := make([]int, 0, 2)
	for i := range a {
		if a[i] != b[i] {
			diff = append(diff, i)
		}
	}
	return len(diff) == 2 && diff[1] == diff[0]+1 && a[diff[0]] == b[diff[1]] && a[diff[1]] == b[diff[0]]
}

func distance(a, b string) int {
	// Optimal string alignment distance counts an adjacent transposition,
	// such as "ehco" -> "echo", as one edit.
	d := make([][]int, len(a)+1)
	for i := range d {
		d[i] = make([]int, len(b)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(a); i++ {
		for j := 1; j <= len(b); j++ {
			cost := 0
			if a[i-1] != b[j-1] {
				cost = 1
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(a)][len(b)]
}
func min(values ...int) int {
	result := values[0]
	for _, value := range values[1:] {
		if value < result {
			result = value
		}
	}
	return result
}

func confirm(prompt string) bool {
	fmt.Fprint(os.Stderr, prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "y"
}
func must(v string, _ error) string { return v }
func fatal(err error)               { fmt.Fprintln(os.Stderr, "fuckgo:", err); os.Exit(2) }
func exitCode(err error) int {
	if e, ok := err.(*exec.ExitError); ok {
		return e.ExitCode()
	}
	return 1
}
