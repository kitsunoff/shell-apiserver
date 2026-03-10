#!/bin/bash
set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ROOT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"

# Configuration
PROVIDERS_DIR="${PROVIDERS_DIR:-$(pwd)/providers}"
BIND_ADDRESS="${BIND_ADDRESS:-127.0.0.1}"
SECURE_PORT="${SECURE_PORT:-7443}"
CERT_DIR="${CERT_DIR:-${ROOT_DIR}/.certs}"
KUBECONFIG_FILE="${KUBECONFIG_FILE:-${ROOT_DIR}/.kubeconfig}"

echo "=== Shell API Server ==="
echo "Providers directory: ${PROVIDERS_DIR}"
echo "Bind address: ${BIND_ADDRESS}:${SECURE_PORT}"
echo ""

# Build if needed
if [ ! -f "${ROOT_DIR}/bin/shell-apiserver" ] || [ "${ROOT_DIR}/main.go" -nt "${ROOT_DIR}/bin/shell-apiserver" ]; then
    echo "Building shell-apiserver..."
    mkdir -p "${ROOT_DIR}/bin"
    go build -o "${ROOT_DIR}/bin/shell-apiserver" "${ROOT_DIR}"
fi

# Generate certificates if needed
if [ ! -f "${CERT_DIR}/ca.crt" ]; then
    echo "Generating certificates..."
    mkdir -p "${CERT_DIR}"

    # 1. Create CA
    openssl req -nodes -new -x509 \
        -keyout "${CERT_DIR}/ca.key" \
        -out "${CERT_DIR}/ca.crt" \
        -subj "/CN=shell-apiserver-ca" \
        2>/dev/null

    # 2. Create server certificate
    openssl req -nodes -new -newkey rsa:4096 \
        -keyout "${CERT_DIR}/server.key" \
        -out "${CERT_DIR}/server.csr" \
        -subj "/CN=shell-apiserver" \
        2>/dev/null

    openssl x509 -req -days 365 \
        -in "${CERT_DIR}/server.csr" \
        -CA "${CERT_DIR}/ca.crt" \
        -CAkey "${CERT_DIR}/ca.key" \
        -set_serial 01 -sha256 \
        -out "${CERT_DIR}/server.crt" \
        -extfile <(echo "subjectAltName=DNS:localhost,IP:127.0.0.1") \
        2>/dev/null

    # 3. Create client certificate for system:masters group
    openssl req -nodes -new -newkey rsa:4096 \
        -keyout "${CERT_DIR}/client.key" \
        -out "${CERT_DIR}/client.csr" \
        -subj "/CN=admin/O=system:masters" \
        2>/dev/null

    openssl x509 -req -days 365 \
        -in "${CERT_DIR}/client.csr" \
        -CA "${CERT_DIR}/ca.crt" \
        -CAkey "${CERT_DIR}/ca.key" \
        -set_serial 02 -sha256 \
        -out "${CERT_DIR}/client.crt" \
        2>/dev/null

    echo "Certificates generated in ${CERT_DIR}"
fi

# Generate kubeconfig
echo "Generating kubeconfig..."
cat > "${KUBECONFIG_FILE}" <<EOF
apiVersion: v1
kind: Config
clusters:
- name: shell-apiserver
  cluster:
    server: https://${BIND_ADDRESS}:${SECURE_PORT}
    certificate-authority: ${CERT_DIR}/ca.crt
contexts:
- name: shell-apiserver
  context:
    cluster: shell-apiserver
    user: admin
current-context: shell-apiserver
users:
- name: admin
  user:
    client-certificate: ${CERT_DIR}/client.crt
    client-key: ${CERT_DIR}/client.key
EOF
echo "Kubeconfig written to: ${KUBECONFIG_FILE}"
echo ""
echo "To use:"
echo "  export KUBECONFIG=${KUBECONFIG_FILE}"
echo "  kubectl get --raw /apis"
echo ""

# List providers
echo "Discovered providers:"
for provider in "${PROVIDERS_DIR}"/*/schema.yaml; do
    if [ -f "$provider" ]; then
        name=$(dirname "$provider" | xargs basename)
        group=$(grep "group:" "$provider" | head -1 | awk '{print $2}')
        kind=$(grep "kind:" "$provider" | head -1 | awk '{print $2}')
        echo "  - ${name} (${group}/${kind})"
    fi
done
echo ""

echo "Starting shell-apiserver..."
echo "Press Ctrl+C to stop"
echo ""

exec "${ROOT_DIR}/bin/shell-apiserver" \
    --providers-dir="${PROVIDERS_DIR}" \
    --secure-port="${SECURE_PORT}" \
    --bind-address="${BIND_ADDRESS}" \
    --tls-cert-file="${CERT_DIR}/server.crt" \
    --tls-private-key-file="${CERT_DIR}/server.key" \
    --client-ca-file="${CERT_DIR}/ca.crt" \
    --kubeconfig="${KUBECONFIG_FILE}" \
    --authentication-kubeconfig="${KUBECONFIG_FILE}" \
    --authorization-kubeconfig="${KUBECONFIG_FILE}" \
    --authentication-skip-lookup \
    "$@"
