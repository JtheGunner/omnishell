#!/bin/sh
# Re-record the README demo: build omnishell from this checkout, run the demo in
# a throwaway container and replace omnishell-demo.cast and omnishell-demo.svg
# next to this script. Needs only Docker. On any failure the existing files stay
# as they are.
set -eu

demo_dir=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
repo_root=$(CDPATH='' cd -- "$demo_dir/../../.." && pwd)
image=omnishell-demo
container=

out=$(mktemp -d)
cleanup() {
    rm -rf "$out"
    if [ -n "$container" ]; then
        docker rm --force "$container" >/dev/null
    fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

go_version=$(awk '$1 == "go" { print $2 }' "$repo_root/go.mod")
docker build --build-arg "GO_VERSION=$go_version" --tag "$image" \
    --file "$demo_dir/Dockerfile" "$repo_root"

# The fixed host name keeps the recording free of machine details.
container=$(docker create --hostname demo "$image")
docker start --attach "$container"
docker cp "$container:/demo/out/." "$out"

mv "$out/omnishell-demo.cast" "$out/omnishell-demo.svg" "$demo_dir/"
echo "updated $demo_dir/omnishell-demo.cast and omnishell-demo.svg"
