#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NET_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
ROOT_DIR="$(cd "$NET_DIR/.." && pwd)"

export PATH="$PATH:$HOME/medchain/fabric-samples/bin"
export FABRIC_CFG_PATH="$HOME/medchain/fabric-samples/config"

cd "$NET_DIR"

echo "=== 1. Starting Fabric CA servers ==="
mkdir -p generated/fabric-ca/{manufacturer,distributor,pharmacy,regulator} generated/organizations generated/channel-artifacts
docker compose -f docker-compose-ca.yaml up -d

for org in manufacturer distributor pharmacy regulator; do
  for i in $(seq 1 30); do
    [ -f "generated/fabric-ca/$org/tls-cert.pem" ] && break
    sleep 1
  done
  [ -f "generated/fabric-ca/$org/tls-cert.pem" ] || { echo "CA $org failed to start"; exit 1; }
done
sleep 2

enroll_org() {
  local org=$1 port=$2 admin_user=$3 officer_user=$4 role=$5 peer_count=$6
  local org_dir="$NET_DIR/generated/organizations/$org"
  local ca_tls="$NET_DIR/generated/fabric-ca/$org/tls-cert.pem"
  local ca_name="ca-$org"

  echo "=== Enrolling $org (port$port) ==="
  export FABRIC_CA_CLIENT_HOME="$org_dir/ca-admin"
  mkdir -p "$FABRIC_CA_CLIENT_HOME"

  fabric-ca-client enroll -u "https://admin:adminpw@localhost:$port" --caname "$ca_name" --tls.certfiles "$ca_tls"

  # Register identities
  fabric-ca-client register --caname "$ca_name" --tls.certfiles "$ca_tls" --id.name "peer0.$org" --id.secret peerpw --id.type peer
  if [ "$peer_count" -eq 2 ]; then
    fabric-ca-client register --caname "$ca_name" --tls.certfiles "$ca_tls" --id.name "peer1.$org" --id.secret peerpw --id.type peer
  fi
  fabric-ca-client register --caname "$ca_name" --tls.certfiles "$ca_tls" --id.name "orderer.$org" --id.secret ordererpw --id.type orderer
  fabric-ca-client register --caname "$ca_name" --tls.certfiles "$ca_tls" --id.name "$admin_user" --id.secret adminpw1 --id.type admin
  fabric-ca-client register --caname "$ca_name" --tls.certfiles "$ca_tls" --id.name "$officer_user" --id.secret userpw --id.type client --id.attrs "role=$role:ecert"

  # Enroll peers
  for idx in $(seq 0 $((peer_count - 1))); do
    local p="peer$idx.$org.example.com"
    local pdir="$org_dir/peers/$p"
    fabric-ca-client enroll -u "https://peer$idx.$org:peerpw@localhost:$port" --caname "$ca_name" --tls.certfiles "$ca_tls" -M "$pdir/msp"
    fabric-ca-client enroll -u "https://peer$idx.$org:peerpw@localhost:$port" --caname "$ca_name" --tls.certfiles "$ca_tls" -M "$pdir/tls" --enrollment.profile tls --csr.hosts "$p" --csr.hosts localhost
    cp "$pdir/tls"/tlscacerts/*.pem "$pdir/tls/ca.crt"
    cp "$pdir/tls/signcerts/cert.pem" "$pdir/tls/server.crt"
    cp "$pdir/tls"/keystore/*_sk "$pdir/tls/server.key"
    chmod 600 "$pdir/tls/server.key"
  done

  # Enroll orderer
  local o="orderer.$org.example.com"
  local odir="$org_dir/orderers/$o"
  fabric-ca-client enroll -u "https://orderer.$org:ordererpw@localhost:$port" --caname "$ca_name" --tls.certfiles "$ca_tls" -M "$odir/msp"
  fabric-ca-client enroll -u "https://orderer.$org:ordererpw@localhost:$port" --caname "$ca_name" --tls.certfiles "$ca_tls" -M "$odir/tls" --enrollment.profile tls --csr.hosts "$o" --csr.hosts localhost
  cp "$odir/tls"/tlscacerts/*.pem "$odir/tls/ca.crt"
  cp "$odir/tls/signcerts/cert.pem" "$odir/tls/server.crt"
  cp "$odir/tls"/keystore/*_sk "$odir/tls/server.key"
  chmod 600 "$odir/tls/server.key"

  # Enroll users (org admin + role officer)
  fabric-ca-client enroll -u "https://$admin_user:adminpw1@localhost:$port" --caname "$ca_name" --tls.certfiles "$ca_tls" -M "$org_dir/users/$admin_user/msp"
  fabric-ca-client enroll -u "https://$officer_user:userpw@localhost:$port" --caname "$ca_name" --tls.certfiles "$ca_tls" -M "$org_dir/users/$officer_user/msp"

  # Org MSP + NodeOUs config.yaml (use CA:TRUE root cert from orderer/tls/ca.crt)
  local ca_cert="localhost-$port-ca-$org.pem"
  mkdir -p "$org_dir/msp/cacerts" "$org_dir/msp/tlscacerts"
  cp "$org_dir/ca-admin/msp/cacerts/$ca_cert" "$org_dir/msp/cacerts/"
  cp "$odir/tls/ca.crt" "$org_dir/msp/tlscacerts/ca.crt"

  cat > "$org_dir/msp/config.yaml" << EOF
NodeOUs:
  Enable: true
  ClientOUIdentifier:
    Certificate: cacerts/$ca_cert
    OrganizationalUnitIdentifier: client
  PeerOUIdentifier:
    Certificate: cacerts/$ca_cert
    OrganizationalUnitIdentifier: peer
  AdminOUIdentifier:
    Certificate: cacerts/$ca_cert
    OrganizationalUnitIdentifier: admin
  OrdererOUIdentifier:
    Certificate: cacerts/$ca_cert
    OrganizationalUnitIdentifier: orderer
EOF

  for d in "$org_dir"/peers/*/msp "$org_dir"/orderers/*/msp "$org_dir"/users/*/msp; do
    [ -d "$d" ] && cp "$org_dir/msp/config.yaml" "$d/"
  done
}

echo "=== 2. Enrolling all 4 organizations ==="
enroll_org manufacturer 7054 mfgadmin   mfg-officer  producer    2
enroll_org distributor  8054 distadmin  dist-officer distributor 1
enroll_org pharmacy     9054 pharmadmin pharmacist   dispenser   1
enroll_org regulator   10054 regadmin   inspector    inspector   1

echo "=== 3. Generating genesis block ==="
FABRIC_CFG_PATH="$NET_DIR/config" configtxgen -profile PharmaChannel -channelID pharmachannel -outputBlock generated/channel-artifacts/pharmachannel.block

echo "=== 4. Starting 14 Fabric nodes ==="
docker compose -f docker-compose-nodes.yaml up -d
sleep 6

echo "=== 5. Joining 4 orderers to pharmachannel ==="
for pair in "manufacturer:7053" "distributor:8053" "pharmacy:9053" "regulator:10053"; do
  org=${pair%%:*}
  port=${pair##*:}
  tls="$NET_DIR/generated/organizations/$org/orderers/orderer.$org.example.com/tls"
  osnadmin channel join --channelID pharmachannel --config-block generated/channel-artifacts/pharmachannel.block -o "localhost:$port" --ca-file "$tls/ca.crt" --client-cert "$tls/server.crt" --client-key "$tls/server.key"
done
sleep 3

set_peer() {
  local org=$1 msp=$2 admin=$3 peer=$4 port=$5
  export CORE_PEER_TLS_ENABLED=true
  export CORE_PEER_LOCALMSPID="$msp"
  export CORE_PEER_TLS_ROOTCERT_FILE="$NET_DIR/generated/organizations/$org/peers/$peer/tls/ca.crt"
  export CORE_PEER_MSPCONFIGPATH="$NET_DIR/generated/organizations/$org/users/$admin/msp"
  export CORE_PEER_ADDRESS="localhost:$port"
}

echo "=== 6. Joining 5 peers to pharmachannel ==="
for p in \
  "manufacturer ManufacturerMSP mfgadmin peer0.manufacturer.example.com 7051" \
  "manufacturer ManufacturerMSP mfgadmin peer1.manufacturer.example.com 7061" \
  "distributor  DistributorMSP  distadmin peer0.distributor.example.com 8051" \
  "pharmacy     PharmacyMSP     pharmadmin peer0.pharmacy.example.com 9051" \
  "regulator    RegulatorMSP    regadmin peer0.regulator.example.com 10051"; do
  set -- $p
  set_peer "$1" "$2" "$3" "$4" "$5"
  peer channel join -b generated/channel-artifacts/pharmachannel.block
done

echo "=== 7. Packaging and installing chaincode ==="
(cd "$ROOT_DIR/chaincode/pharmatrace" && go mod vendor)
peer lifecycle chaincode package generated/pharmatrace.tar.gz --path "$ROOT_DIR/chaincode/pharmatrace" --lang golang --label pharmatrace_1.0
CC_PACKAGE_ID=$(peer lifecycle chaincode calculatepackageid generated/pharmatrace.tar.gz)

for p in \
  "manufacturer ManufacturerMSP mfgadmin peer0.manufacturer.example.com 7051" \
  "manufacturer ManufacturerMSP mfgadmin peer1.manufacturer.example.com 7061" \
  "distributor  DistributorMSP  distadmin peer0.distributor.example.com 8051" \
  "pharmacy     PharmacyMSP     pharmadmin peer0.pharmacy.example.com 9051" \
  "regulator    RegulatorMSP    regadmin peer0.regulator.example.com 10051"; do
  set -- $p
  set_peer "$1" "$2" "$3" "$4" "$5"
  peer lifecycle chaincode install generated/pharmatrace.tar.gz
done

echo "=== 8. Approving and committing chaincode ==="
ORDERER_CA="$NET_DIR/generated/organizations/manufacturer/orderers/orderer.manufacturer.example.com/tls/ca.crt"
POLICY="OutOf(2, 'ManufacturerMSP.peer', 'DistributorMSP.peer', 'PharmacyMSP.peer')"
COL_CFG="$ROOT_DIR/chaincode/pharmatrace/collections/collections_config.json"

for p in \
  "manufacturer ManufacturerMSP mfgadmin peer0.manufacturer.example.com 7051" \
  "distributor  DistributorMSP  distadmin peer0.distributor.example.com 8051" \
  "pharmacy     PharmacyMSP     pharmadmin peer0.pharmacy.example.com 9051" \
  "regulator    RegulatorMSP    regadmin peer0.regulator.example.com 10051"; do
  set -- $p
  set_peer "$1" "$2" "$3" "$4" "$5"
  peer lifecycle chaincode approveformyorg \
    -o localhost:7050 --ordererTLSHostnameOverride orderer.manufacturer.example.com \
    --tls --cafile "$ORDERER_CA" \
    --channelID pharmachannel --name pharmatrace --version 1.0 \
    --package-id "$CC_PACKAGE_ID" --sequence 1 \
    --signature-policy "$POLICY" \
    --collections-config "$COL_CFG"
done

peer lifecycle chaincode commit \
  -o localhost:7050 --ordererTLSHostnameOverride orderer.manufacturer.example.com \
  --tls --cafile "$ORDERER_CA" \
  --channelID pharmachannel --name pharmatrace --version 1.0 --sequence 1 \
  --signature-policy "$POLICY" --collections-config "$COL_CFG" \
  --peerAddresses localhost:7051 --tlsRootCertFiles "$NET_DIR/generated/organizations/manufacturer/peers/peer0.manufacturer.example.com/tls/ca.crt" \
  --peerAddresses localhost:8051 --tlsRootCertFiles "$NET_DIR/generated/organizations/distributor/peers/peer0.distributor.example.com/tls/ca.crt" \
  --peerAddresses localhost:9051 --tlsRootCertFiles "$NET_DIR/generated/organizations/pharmacy/peers/peer0.pharmacy.example.com/tls/ca.crt" \
  --peerAddresses localhost:10051 --tlsRootCertFiles "$NET_DIR/generated/organizations/regulator/peers/peer0.regulator.example.com/tls/ca.crt"

peer lifecycle chaincode querycommitted --channelID pharmachannel --name pharmatrace
echo "=== PharmaTrace network is UP and ready ==="