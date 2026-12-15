#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NET_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

echo "=== Stopping Fabric nodes and CAs ==="
docker compose -f "$NET_DIR/docker-compose-nodes.yaml" down -v --remove-orphans || true
docker compose -f "$NET_DIR/docker-compose-ca.yaml" down -v --remove-orphans || true

echo "=== Removing pharmatrace chaincode containers and images ==="
CC_CONTAINERS=$(docker ps -aq --filter "name=dev-peer.*pharmatrace" || true)
if [ -n "$CC_CONTAINERS" ]; then
  docker rm -f $CC_CONTAINERS || true
fi

CC_IMAGES=$(docker images -q "dev-peer*pharmatrace*" || true)
if [ -n "$CC_IMAGES" ]; then
  docker rmi -f $CC_IMAGES || true
fi

echo "=== Cleaning generated/ (including root-owned CA files) ==="
if [ -d "$NET_DIR/generated" ]; then
  docker run --rm -v "$NET_DIR/generated:/gen" busybox:latest sh -c 'rm -rf /gen/*'
  rm -rf "$NET_DIR/generated"
fi

echo "=== Clean complete ==="