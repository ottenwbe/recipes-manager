#!/usr/bin/env bash

set -uex pipefail

DB_CONTAINER_NAME="test-db"

cleanup() {
    echo "Cleaning up..."
    docker stop "$DB_CONTAINER_NAME" > /dev/null 2>&1 || true
    docker rm "$DB_CONTAINER_NAME" > /dev/null 2>&1 || true
    echo "Cleanup complete."
}
trap cleanup EXIT

echo "Prepare tests..."

# run a mongo-db
docker run -d --name=$DB_CONTAINER_NAME -p 27018:27017 mongo:8

echo "Waiting for MongoDB to be ready..."
until docker exec $DB_CONTAINER_NAME mongosh --port 27017 --eval "db.adminCommand('ping')" >/dev/null 2>&1; do
  sleep 1
done

mkdir -p ~/.recipes-manager

{
    echo "recipeDB:"
    echo "  host: mongodb://127.0.0.1:27018"
} > ~/.recipes-manager/recipes-manager-config.yml

echo "Testing..."

go tool github.com/onsi/ginkgo/v2/ginkgo -v -cover ./...

echo "Collecting results"

# delete outdated result iff they exist
rm -rf test/results
rm -rf test/coverage

mkdir -p test/results
mkdir -p test/coverage

# remove existing test container
# or ignore the error if the container does not exist
docker stop test-db | true
docker rm -v test-db | true

echo "Cleanup..."
