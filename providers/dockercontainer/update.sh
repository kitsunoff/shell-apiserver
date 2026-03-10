#!/bin/sh
set -e

NAME="$1"

if [ -z "$NAME" ]; then
  echo "Usage: update.sh <name>" >&2
  exit 4
fi

# Read JSON from stdin
INPUT=$(cat)

# Check if container exists
if ! docker inspect "$NAME" >/dev/null 2>&1; then
  echo "Container $NAME not found" >&2
  exit 2
fi

# For Docker containers, we can't update most properties
# This is a simplified implementation that just returns the current state
# A real implementation might recreate the container with new settings

echo "Warning: Docker containers cannot be updated in place, returning current state" >&2

exec "$(dirname "$0")/read.sh" "$NAME"
