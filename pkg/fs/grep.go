package fs

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Result represents a single pattern match with its file path and line number.
type Result struct {
	Path   string
	LineNr int
}

func findPattern(file *os.File, pattern string) ([]*Result, bool) {
	var results []*Result
	lineIdx := 1

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		if strings.Contains(scanner.Text(), pattern) {
			results = append(results, &Result{Path: file.Name(), LineNr: lineIdx})
		}
		lineIdx++
	}
	file.Close()
	return results, len(results) > 0
}

func find(pattern, filename string) ([]*Result, error) {
	file, err := os.OpenFile(filename, os.O_RDONLY, os.ModePerm)
	if err != nil {
		return nil, err
	}
	results, ok := findPattern(file, pattern)
	if ok {
		return results, nil
	}
	return nil, nil
}

// Grep recursively searches directories for lines containing pattern.
func Grep(pattern string, dirnames []string, results []*Result) ([]*Result, error) {
	for _, dirname := range dirnames {
		files, err := os.ReadDir(dirname)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			fullPath := filepath.Join(dirname, file.Name())
			if file.IsDir() {
				r, err := Grep(pattern, []string{fullPath}, results)
				if err != nil {
					return nil, err
				}
				results = append(results, r...)
				continue
			}
			found, err := find(pattern, fullPath)
			if err != nil {
				return nil, err
			}
			results = append(results, found...)
		}
	}
	return results, nil
}
