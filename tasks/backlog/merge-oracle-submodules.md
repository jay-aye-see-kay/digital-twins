# Submodules in the merge oracle

Card 245's oracle (`TestMergesMatchGit`) makes no submodules. In a merge, two sides that pin different commits of a submodule always conflict in the twin (`mergeEntry`, believed); git takes the one that contains the other when it can see the submodule's history, which a bare repository written by the twin can't. Give the oracle's trees a submodule entry, see what `git merge-tree` answers without the submodule's objects, and fix or declare the difference.
