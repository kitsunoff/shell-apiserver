#!/bin/sh
set -e

# List all containers and format as Kubernetes list
docker ps -a --format json | jq --slurp --arg ns "${NAMESPACE:-default}" '{
  apiVersion: "shell.io/v1",
  kind: "DockerContainerList",
  metadata: {},
  items: [.[] | {
    apiVersion: "shell.io/v1",
    kind: "DockerContainer",
    metadata: {
      name: .Names,
      namespace: $ns,
      creationTimestamp: .CreatedAt
    },
    spec: {
      image: .Image
    },
    status: {
      phase: (if .State == "running" then "Running" elif .State == "exited" then "Stopped" else "Failed" end),
      containerId: .ID
    }
  }]
}'
