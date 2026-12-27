# More that a runner rule could say

What [runner rules](../../docs/runners.md) leave out, for any twin. None is needed for a run to go to its end.

- **Times that vary**: `run_for` and `start_after` are the same for every job of a rule, so a history of durations is as flat as its rules are few. A spread, drawn as a `share` is, would do.
- **Steps as they go**: a job's steps are told as it starts and as it ends. A report at each step's end would show `gh run watch` and a poll of the jobs API what goes on, at an event a step.
- **A limit on how many jobs run at once**: a queue of a busy week, whose waiting times an analytics store shows. Buildkite's has it by naming agents.
- **A job's token**: what a job of a rule does with it, such as a comment, a status or a push, isn't a rule's to say.
