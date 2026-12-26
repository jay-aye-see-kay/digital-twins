# gh's differential test races its own log

`scripts/gh-differential.sh` starts the twin in the background with its errors to `$WORK/twin.log`, and reads that file at once in a loop. On a busy machine the shell in the background hasn't made the file yet, `sed` fails, and the script stops (`sed: can't read …/twin.log`), so `TestGhDifferential` fails. Seen once, under the whole suite, and passing alone. Making the file before the twin starts would do.
