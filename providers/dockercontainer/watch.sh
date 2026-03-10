#!/bin/sh

# Watch for docker events and emit Kubernetes watch events
# This uses docker events to get real-time notifications

trap 'exit 0' TERM INT

# First, emit ADDED events for all existing containers
docker ps -a --format json | while read -r line; do
  NAME=$(echo "$line" | jq -r '.Names')
  echo "{\"type\": \"ADDED\", \"object\": $($(dirname "$0")/read.sh "$NAME" 2>/dev/null)}"
done

# Then watch for new events
docker events --format json --filter 'type=container' | while read -r event; do
  ACTION=$(echo "$event" | jq -r '.Action')
  NAME=$(echo "$event" | jq -r '.Actor.Attributes.name')

  case "$ACTION" in
    create|start)
      OBJ=$($(dirname "$0")/read.sh "$NAME" 2>/dev/null)
      if [ -n "$OBJ" ]; then
        echo "{\"type\": \"ADDED\", \"object\": $OBJ}"
      fi
      ;;
    stop|pause|unpause|update)
      OBJ=$($(dirname "$0")/read.sh "$NAME" 2>/dev/null)
      if [ -n "$OBJ" ]; then
        echo "{\"type\": \"MODIFIED\", \"object\": $OBJ}"
      fi
      ;;
    destroy|die)
      # For delete, we need to construct a minimal object since container is gone
      echo "{\"type\": \"DELETED\", \"object\": {\"apiVersion\": \"shell.io/v1\", \"kind\": \"DockerContainer\", \"metadata\": {\"name\": \"$NAME\", \"namespace\": \"${NAMESPACE:-default}\"}}}"
      ;;
  esac
done
