package main

import (
	"bufio"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Request struct {
	Command string `json:"command"`
	Stderr  string `json:"stderr"`
	CWD     string `json:"cwd"`
}

var destructive = regexp.MustCompile(`(?i)(^|[;&|]\s*)(rm\s+(-[a-z]*r[a-z]*|--recursive)|mkfs\b|dd\s+|shred\b|:\(\)\s*\{|shutdown\b|reboot\b|>(>|\s|/)|git\s+reset\s+--hard|git\s+clean\s+-[a-z]*f|drop\s+(database|table)|truncate\s+table)`)
var sudo = regexp.MustCompile(`(?i)(^|[;&|]\s*)sudo\b`)

//go:embed fuckgo.zsh
var zshIntegration string

const red = "\033[31m"
const reset = "\033[0m"

func main() {
	command := flag.String("command", "", "the command that failed")
	shellInit := flag.String("integration", "", "print shell integration")
	stderr := flag.String("stderr", "", "stderr from the failed command")
	flag.Parse()
	if *shellInit != "" {
		fmt.Print(zshIntegration)
		return
	}

	cwd, err := os.Getwd()
	if err != nil {
		fatal(err)
	}
	req := Request{Command: *command, Stderr: *stderr, CWD: cwd}

	if strings.TrimSpace(req.Command) == "" {
		fatal(errors.New("No fucked up command supplied; make sure you install the shell integration"))
	}

	fix, err := suggest(req)
	if err != nil {
		fatal(err)
	}
	fix = strings.TrimSpace(fix)
	if fix == "" {
		fmt.Fprintf(os.Stderr, "%sI don't give a fuck.%s\n", red, reset)
		return
	}

	fmt.Fprintf(os.Stderr, "suggestion: %s\n", fix)

	if sudo.MatchString(fix) || destructive.MatchString(fix) {
		if sudo.MatchString(fix) {
			fmt.Fprintln(os.Stderr, "Fuckgo: this command requires elevated permissions")
		} else {
			fmt.Fprintln(os.Stderr, "Fuckgo: this command may be destructive")
		}
		if !confirm("Run it? [y/N] ") {
			fmt.Fprintf(os.Stderr, "%sFuck this command anyways.%s\n", red, reset)
			return
		}
	}
	fmt.Printf("Suggestion: %s\n", fix)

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
	if bestScore > 0 {
		return best
	}
	if permissionFailure(r.Stderr) && !sudo.MatchString(r.Command) {
		return "sudo " + strings.Join(parts, " ")
	}
	if bestScore == 0 {
		return ""
	}
	return best
}

func permissionFailure(stderr string) bool {
	s := strings.ToLower(stderr)
	for _, phrase := range []string{"requires superuser", "superuser privileges", "permission denied", "operation not permitted", "must be root", "need to be root", "not permitted"} {
		if strings.Contains(s, phrase) {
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
func fatal(err error) { fmt.Fprintln(os.Stderr, "Fuckgo:", err); os.Exit(2) }
func exitCode(err error) int {
	var e *exec.ExitError
	if errors.As(err, &e) && e.ExitCode() >= 0 {
		return e.ExitCode()
	}
	return 1
}
