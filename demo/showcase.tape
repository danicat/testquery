# TestQuery (tq) scripted terminal showcase
# Run from the repository root:
#   make build && vhs demo/showcase.tape

Output "out/showcase.mp4"

Set Shell "bash"
Set Width 1280
Set Height 720
Set FontSize 18
Set Padding 28
Set Framerate 30
Set TypingSpeed 55ms
Set WindowBar Colorful
Set Theme "Catppuccin Mocha"

# Scene 0: Settled opening screen (local ./bin/tq on PATH, clean prompt, zero personal paths)
Hide
Type `unset PROMPT_COMMAND && export PATH="$PWD/bin:$PATH" PS1='$ ' && clear && tq version && ls -1 testdata`
Enter
Sleep 500ms
Show
Sleep 3.0s

# Scene 1: Build a persistent SQLite test and coverage database
Ctrl+L
Type "tq build --pkg ./testdata --output tq.db --force"
Enter
Wait+Line@30s /^\$$/
Sleep 2.5s
Type `tq query --db tq.db "SELECT * FROM metadata;"`
Enter
Sleep 3.0s

# Scene 2: Inspect the built-in views documented by tq schema
Ctrl+L
Type `tq schema | sed -n '/^## Built-in Views/,/^## Common Queries/{ /^## Common Queries/d; p; }'`
Enter
Sleep 4.0s

# Scene 3: Run offline SQL queries against tests and file coverage
Ctrl+L
Type `tq query --db tq.db "SELECT test, status FROM leaf_tests;"`
Enter
Sleep 3.0s
Type `tq query --db tq.db "SELECT file, covered_stmts, coverage_pct FROM file_coverage;"`
Enter
Sleep 3.5s

# Scene 4: Map a specific source file and line back to covering tests
Ctrl+L
Type "tq explain testdata/div.go:29 --db tq.db"
Enter
Sleep 3.5s

# Scene 5: Explore coverage gaps and failures in the read-only SQL shell
Ctrl+L
Type "tq shell --db tq.db"
Enter
Sleep 700ms
Type "SELECT file, function_name FROM missing_coverage;"
Enter
Sleep 3.0s
Type "SELECT test, elapsed FROM failed_tests;"
Enter
Sleep 3.5s
Ctrl+D
Sleep 1.5s
