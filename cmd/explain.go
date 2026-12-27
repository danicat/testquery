// Copyright (c) 2026 Google LLC
//
// Permission is hereby granted, free of charge, to any person obtaining a copy
// of this software and associated documentation files (the "Software"), to deal
// in the Software without restriction, including without limitation the rights
// to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
// copies of the Software, and to permit persons to whom the Software is
// furnished to do so, subject to the following conditions:
//
// The above copyright notice and this permission notice shall be included in
// all copies or substantial portions of the Software.
//
// THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
// IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
// FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
// AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
// LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
// OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
// SOFTWARE.

package cmd

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/danicat/testquery/internal/query"
	"github.com/spf13/cobra"
)

const explainQuery = `
	SELECT DISTINCT test_name
	FROM test_coverage
	WHERE (file = ? OR file LIKE ? ESCAPE '\')
	AND start_line <= ?
	AND end_line >= ?
	AND count > 0
	ORDER BY test_name ASC`

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func parseExplainTarget(target string) (string, int, error) {
	idx := strings.LastIndex(target, ":")
	if idx <= 0 || idx == len(target)-1 {
		return "", 0, fmt.Errorf("invalid format, expected file:line")
	}

	filename := target[:idx]
	if strings.TrimSpace(filename) == "" {
		return "", 0, fmt.Errorf("invalid format, expected file:line")
	}

	line, err := strconv.Atoi(target[idx+1:])
	if err != nil {
		return "", 0, fmt.Errorf("invalid line number: %w", err)
	}
	if line <= 0 {
		return "", 0, fmt.Errorf("invalid line number %d: must be greater than 0", line)
	}

	return filename, line, nil
}

func buildExplainQuery(filename string, line int) (string, []any) {
	suffixPattern := "%/" + escapeLike(filename)
	return explainQuery, []any{filename, suffixPattern, line, line}
}

var explainCmd = &cobra.Command{
	Use:   "explain [file:line]",
	Short: "Find tests covering a specific line of code.",
	Long: `Identifies all tests that execute the specified file and line.

Example:
  tq explain main.go:50 --db testquery.db`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dbFile, _ := cmd.Flags().GetString("db")
		pkg, _ := cmd.Flags().GetString("pkg")

		if dbFile != "" && cmd.Flags().Changed("pkg") {
			return fmt.Errorf("cannot use --db (offline mode) and --pkg (live mode) together")
		}

		filename, line, err := parseExplainTarget(args[0])
		if err != nil {
			return err
		}

		q, queryArgs := buildExplainQuery(filename, line)

		if dbFile != "" {
			return runQuery(q, dbFile, "table", query.WithArgs(queryArgs...))
		}

		return RunQueryInMemoryWithOptions(os.Stdout, q, pkg, "table", true, query.WithArgs(queryArgs...))
	},
}

func init() {
	rootCmd.AddCommand(explainCmd)
	explainCmd.Flags().StringVar(&dbFile, "db", "", "database file name")
	explainCmd.Flags().String("pkg", "./...", "package specifier")
}
