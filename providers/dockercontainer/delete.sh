#!/bin/sh
set -e

NAME="$1"

if [ -z "$NAME" ]; then
  echo "Usage: delete.sh <name>" >&2
  exit 4
fi

# Check if container exists
if ! docker inspect "$NAME" >/dev/null 2>&1; then
  echo "Container $NAME not found" >&2
  exit 2
fi

# Stop and remove container
docker stop "$NAME" 2>/dev/null || true
docker rm "$NAME"
