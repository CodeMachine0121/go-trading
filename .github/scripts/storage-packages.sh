#!/usr/bin/env bash
# Prints the import path of every package with a storage test. A storage test is one that reads TEST_POSTGRES_DSN, so
# the answer follows the tests wherever they move. The acceptance tests read it too, but they have a step of their own:
# without their build tag there is nothing in that folder to list.
set -euo pipefail

folders=$(git grep -l 'TEST_POSTGRES_DSN' -- '*_test.go' ':!test/acceptance' | xargs -n1 dirname | sort -u | sed 's#^#./#' || true)
if [ -z "$folders" ]; then
  echo "::error::no test reads TEST_POSTGRES_DSN — the storage tests are gone or read another variable" >&2
  exit 1
fi
go list $folders
