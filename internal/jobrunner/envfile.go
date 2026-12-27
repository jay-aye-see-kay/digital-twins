package jobrunner

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// The environment files of a step, GITHUB_OUTPUT, GITHUB_ENV and GITHUB_PATH: "name=value",
// or for a value of several lines "name<<delimiter", the lines, and the delimiter
// (documented, workflow commands).

// ErrEnvFile is an environment file that isn't written as the page says.
var ErrEnvFile = errors.New("an environment file")

func readPairs(path string) (pairs, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: a file that the runner made for the step
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrEnvFile, err)
	}
	var out pairs
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if line == "" {
			continue
		}
		equals, heredoc := strings.Index(line, "="), strings.Index(line, "<<")
		if heredoc >= 0 && (equals < 0 || heredoc < equals) {
			name, delimiter := line[:heredoc], line[heredoc+2:]
			if name == "" || delimiter == "" {
				return nil, fmt.Errorf("%w: %q: a name and a delimiter belong around <<", ErrEnvFile, line)
			}
			end := i + 1
			for end < len(lines) && lines[end] != delimiter {
				end++
			}
			if end == len(lines) {
				return nil, fmt.Errorf("%w: the value of %q has no line %q to end it", ErrEnvFile, name, delimiter)
			}
			out = append(out, pair{name, strings.Join(lines[i+1:end], "\n")})
			i = end
			continue
		}
		if equals <= 0 {
			return nil, fmt.Errorf("%w: %q: want name=value", ErrEnvFile, line)
		}
		out = append(out, pair{line[:equals], line[equals+1:]})
	}
	return out, nil
}

// readLines are the lines of GITHUB_PATH, each a directory.
func readLines(path string) ([]string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: a file that the runner made for the step
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrEnvFile, err)
	}
	var out []string
	for line := range strings.SplitSeq(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out, nil
}
