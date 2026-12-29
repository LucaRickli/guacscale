#!/bin/sh
# Runs in the certs container: a throwaway CA and a leaf for headscale.test.
set -eu
cd /certs
[ -f leaf.pem ] && exit 0

openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 7 \
	-subj "/CN=Guacscale e2e CA" -keyout ca-key.pem -out ca.pem \
	-addext basicConstraints=critical,CA:TRUE -addext keyUsage=critical,keyCertSign,cRLSign

cat > leaf.ext <<EXT
basicConstraints=CA:FALSE
keyUsage=critical,digitalSignature
extendedKeyUsage=serverAuth
subjectAltName=DNS:headscale.test
EXT
openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
	-subj "/CN=headscale.test" -keyout leaf-key.pem -out leaf.csr
openssl x509 -req -in leaf.csr -CA ca.pem -CAkey ca-key.pem -CAcreateserial \
	-days 7 -extfile leaf.ext -out leaf.pem

chmod -R a+rX .
