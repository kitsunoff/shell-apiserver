#!/bin/sh
set -e

# Read JSON from stdin
INPUT=$(cat)

# Extract fields
NAME=$(echo "$INPUT" | jq -r '.metadata.name')
IMAGE=$(echo "$INPUT" | jq -r '.spec.image')
COMMAND=$(echo "$INPUT" | jq -r '.spec.command // [] | @sh')

if [ -z "$NAME" ] || [ "$NAME" = "null" ]; then
  echo "metadata.name is required" >&2
  exit 4
fi

if [ -z "$IMAGE" ] || [ "$IMAGE" = "null" ]; then
  echo "spec.image is required" >&2
  exit 4
fi

# Check if container already exists
if docker inspect "$NAME" >/dev/null 2>&1; then
  echo "Container $NAME already exists" >&2
  exit 3
fi

# Build environment args
ENV_ARGS=""
for key in $(echo "$INPUT" | jq -r '.spec.env // {} | keys[]'); do
  value=$(echo "$INPUT" | jq -r --arg k "$key" '.spec.env[$k]')
  ENV_ARGS="$ENV_ARGS -e $key=$value"
done

# Create container
if [ -n "$COMMAND" ] && [ "$COMMAND" != "''" ]; then
  eval docker create --name "$NAME" $ENV_ARGS "$IMAGE" $COMMAND >/dev/null
else
  docker create --name "$NAME" $ENV_ARGS "$IMAGE" >/dev/null
fi

# Return created object
exec "$(dirname "$0")/read.sh" "$NAME"
