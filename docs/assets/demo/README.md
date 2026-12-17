# README demo

The animated terminal at the top of the project README. It shows the "Quick
start" commands (`omnishell init`, `omnishell enable fzf`, `omnishell apply`,
`exec $SHELL`) with the real output of the binary.

## Re-record

You need Docker and network access, nothing else. From the repository root:

```sh
docs/assets/demo/record.sh
```

The script builds omnishell from your checkout (uncommitted changes included),
runs the demo in a throwaway Alpine container, and replaces both artifacts. Your
home directory and your installed packages are not touched. The container is
removed afterwards; the image `omnishell-demo` stays as a build cache, and
`docker rmi omnishell-demo` deletes it.

If a command in the demo fails, or the cast is not 15 to 20 seconds long, the
script exits non-zero and keeps the existing artifacts.

## When to re-record

- The visible output of `omnishell init`, `enable` or `apply` changed.
- The commands in the README's "Quick start" section changed. Update
  `driver.exp` first.

Open `omnishell-demo.svg` in a browser and watch it once before you commit both
artifacts together.

## Files

| File | Purpose |
|------|---------|
| `omnishell-demo.svg` | Animation embedded in the project README |
| `omnishell-demo.cast` | Its source, an asciicast v2 recording |
| `record.sh` | Entry point: builds the image, runs it, copies the artifacts out |
| `Dockerfile` | Demo environment with the pinned tool versions |
| `session.sh` | Runs in the container: records, checks the length, renders the SVG |
| `driver.exp` | Types the commands into bash; the pauses are set here |
| `bashrc` | Prompt of the demo shell |

The recording stays in asciicast v2 because `svg-term` does not read v3, the
default format of asciinema 3. Keep that in mind when you update the versions in
the `Dockerfile`.
