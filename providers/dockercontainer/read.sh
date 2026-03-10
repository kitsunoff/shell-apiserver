#!/bin/sh
set -e

NAME="$1"

if [ -z "$NAME" ]; then
  echo "Usage: read.sh <name>" >&2
  exit 4
fi

# Check if container exists
if ! docker inspect "$NAME" >/dev/null 2>&1; then
  echo "Container $NAME not found" >&2
  exit 2
fi

# Get container info
docker inspect "$NAME" | jq --arg ns "${NAMESPACE:-default}" '.[0] | {
  apiVersion: "shell.io/v1",
  kind: "DockerContainer",
  metadata: {
    name: .Name | ltrimstr("/"),
    namespace: $ns,
    creationTimestamp: .Created
  },
  spec: {
    image: .Config.Image,
    command: .Config.Cmd,
    env: (.Config.Env // [] | map(split("=") | {(.[0]): .[1]}) | add // {})
  },
  status: {
    phase: (if .State.Running then "Running" elif .State.ExitCode == 0 then "Stopped" else "Failed" end),
    containerId: .Id,
    startedAt: .State.StartedAt
  }
}'
