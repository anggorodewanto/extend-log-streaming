#!/bin/bash

set -eou pipefail

shopt -s globstar

find_all_proto_files() {
  find "${PROTO_DIR}" -maxdepth 1 -name "*.proto" -type f
}

PROTO_DIR="${1:-pkg/proto}"
OUT_DIR="${2:-pkg/pb}"
APIDOCS_DIR="${3:-gateway/apidocs}"

# Clean previously generated files.
rm -rf "${OUT_DIR:?}"/* && \
  mkdir -p "${OUT_DIR:?}"

# Clean previously generated swagger files.
rm -rf "${APIDOCS_DIR:?}"/* && \
  mkdir -p "${APIDOCS_DIR}"

# Step 1: Generate Go code for ALL proto files
protoc \
  -I "${PROTO_DIR}" \
  --go_out="${OUT_DIR}" \
  --go_opt=paths=source_relative \
  --go-grpc_out="${OUT_DIR}" \
  --go-grpc_opt=paths=source_relative,require_unimplemented_servers=false \
  --grpc-gateway_out=logtostderr=true:"${OUT_DIR}" \
  --grpc-gateway_opt=paths=source_relative \
  $(find_all_proto_files)

# Step 2: Generate OpenAPI/Swagger for proto files with HTTP endpoints
protoc \
  -I "${PROTO_DIR}" \
  --openapiv2_out "${APIDOCS_DIR}" \
  --openapiv2_opt=logtostderr=true \
  "${PROTO_DIR}"/service.proto

protoc \
  -I "${PROTO_DIR}" \
  --openapiv2_out "${APIDOCS_DIR}" \
  --openapiv2_opt=logtostderr=true \
  "${PROTO_DIR}"/logstreaming.proto

