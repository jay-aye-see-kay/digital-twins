# A directory rename that moves a file into another file's way

> git lists one conflicting path where the twin lists two. No outcome differs: both conflict.

Found by the merge oracle's random cases of submodules (card 291), but it needs none. Smallest history (the fixed case "a directory rename that moves a file into a directory of another file's name" in `internal/gitmodel/mergesubmodules_test.go`):

- base: `d/y`;
- ours adds `d/z` and `d/w/x`;
- theirs renames `d` to `n`, and adds the file `n/w`.

git moves `d/w/x` to `n/w/x`, where `n/w` is a file. Its tree keeps the file `n/w` and loses `n/w/x`, and it lists `n/w/x` and `n/z`, with no file/directory conflict. The twin lists `n/w` too (`fileInTheWay`). The next fixed case is a longer history where git keeps the moved file and loses the other. The oracle declares it (`classUnlisted`).

To follow git: call a file in the way of a directory only where one of the three trees had a directory of its name before the renames (`mergePath.dirs`). It looks like a few lines in `merger.finish`, not tried. It looks like a git bug, so a later git may list both.
