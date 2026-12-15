#!/usr/bin/env bash
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NET_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"

export PATH="$PATH:$HOME/medchain/fabric-samples/bin"
export FABRIC_CFG_PATH="$HOME/medchain/fabric-samples/config"

RUN_ID=$(date +%s)
B5="T5_${RUN_ID}"
B6="T6_${RUN_ID}"
B8="T8_${RUN_ID}"
B10="T10_${RUN_ID}"
B11_A="T11A_${RUN_ID}"
B11_B="T11B_${RUN_ID}"

PASS_COUNT=0
FAIL_COUNT=0

pass() { echo "[PASS] $1"; PASS_COUNT=$((PASS_COUNT + 1)); }
fail() { echo "[FAIL] $1: $2"; FAIL_COUNT=$((FAIL_COUNT + 1)); }

set_user() {
  local org=$1 msp=$2 user=$3 peer=$4 port=$5
  export CORE_PEER_TLS_ENABLED=true
  export CORE_PEER_LOCALMSPID="$msp"
  export CORE_PEER_TLS_ROOTCERT_FILE="$NET_DIR/generated/organizations/$org/peers/$peer/tls/ca.crt"
  export CORE_PEER_MSPCONFIGPATH="$NET_DIR/generated/organizations/$org/users/$user/msp"
  export CORE_PEER_ADDRESS="localhost:$port"
}

ORDERER_CA="$NET_DIR/generated/organizations/manufacturer/orderers/orderer.manufacturer.example.com/tls/ca.crt"
P0_MFG_TLS="$NET_DIR/generated/organizations/manufacturer/peers/peer0.manufacturer.example.com/tls/ca.crt"
P0_DIST_TLS="$NET_DIR/generated/organizations/distributor/peers/peer0.distributor.example.com/tls/ca.crt"

invoke_2() {
  peer chaincode invoke \
    -o localhost:7050 --ordererTLSHostnameOverride orderer.manufacturer.example.com \
    --tls --cafile "$ORDERER_CA" \
    -C pharmachannel -n pharmatrace \
    --peerAddresses localhost:7051 --tlsRootCertFiles "$P0_MFG_TLS" \
    --peerAddresses localhost:8051 --tlsRootCertFiles "$P0_DIST_TLS" \
    --waitForEvent "$@" 2>&1
}

# T1: Clean start (all 18 containers Up)
UP_CNT=$(docker ps --filter "status=running" --format '{{.Names}}' | grep -E '^(ca|orderer|peer[01]|couchdb)' | wc -l)
[ "$UP_CNT" -ge 18 ] && pass "T1 Clean start ($UP_CNT containers running)" || fail "T1 Clean start" "only $UP_CNT containers running"

# T2: Ordering service active on all 4
T2_OK=true
for pair in "manufacturer:7053" "distributor:8053" "pharmacy:9053" "regulator:10053"; do
  org=${pair%%:*}; port=${pair##*:}
  tls="$NET_DIR/generated/organizations/$org/orderers/orderer.$org.example.com/tls"
  OUT=$(osnadmin channel list --channelID pharmachannel -o "localhost:$port" --ca-file "$tls/ca.crt" --client-cert "$tls/server.crt" --client-key "$tls/server.key" 2>&1 || true)
  echo "$OUT" | grep -q '"status": *"active"' || T2_OK=false
done
$T2_OK && pass "T2 Ordering service" || fail "T2 Ordering service" "not all orderers active"

# T3: Channel configuration
set_user manufacturer ManufacturerMSP mfgadmin peer0.manufacturer.example.com 7051
peer channel fetch config /tmp/pt_cfg.pb -c pharmachannel -o localhost:7050 --ordererTLSHostnameOverride orderer.manufacturer.example.com --tls --cafile "$ORDERER_CA" >/dev/null 2>&1
CFG_JSON=$(FABRIC_CFG_PATH="$NET_DIR/config" configtxgen -inspectBlock /tmp/pt_cfg.pb 2>/dev/null || true)
if grep -q '"BFT"' <<< "$CFG_JSON" && grep -q '"V3_0"' <<< "$CFG_JSON" && grep -q 'AnchorPeers' <<< "$CFG_JSON"; then
  pass "T3 Channel configuration"
else
  fail "T3 Channel configuration" "missing BFT/V3_0/AnchorPeers"
fi

# T4: Identities & role attributes
T4_OK=true
for pair in "manufacturer:mfg-officer:producer" "distributor:dist-officer:distributor" "pharmacy:pharmacist:dispenser" "regulator:inspector:inspector"; do
  IFS=':' read -r org user role <<< "$pair"
  CERT="$NET_DIR/generated/organizations/$org/users/$user/msp/signcerts/cert.pem"
  openssl x509 -in "$CERT" -noout -issuer | grep -q "ca.$org.example.com" || T4_OK=false
  openssl x509 -in "$CERT" -noout -text | grep -q "$role" || T4_OK=false
done
$T4_OK && pass "T4 Identities" || fail "T4 Identities" "issuer or role attribute mismatch"

# T5: Happy path
FUTURE=$(($(date +%s) + 3600))
set_user manufacturer ManufacturerMSP mfg-officer peer0.manufacturer.example.com 7051
invoke_2 -c "{\"function\":\"CreateBatch\",\"Args\":[\"$B5\",\"Paracetamol\",\"50\",\"2026-12-01\",\"$FUTURE\",\"qchash1\"]}" >/dev/null
invoke_2 -c "{\"function\":\"TransferBatch\",\"Args\":[\"$B5\",\"DistributorMSP\"]}" >/dev/null
set_user distributor DistributorMSP dist-officer peer0.distributor.example.com 8051
invoke_2 -c "{\"function\":\"AcceptBatch\",\"Args\":[\"$B5\"]}" >/dev/null
invoke_2 -c "{\"function\":\"TransferBatch\",\"Args\":[\"$B5\",\"PharmacyMSP\"]}" >/dev/null
set_user pharmacy PharmacyMSP pharmacist peer0.pharmacy.example.com 9051
invoke_2 -c "{\"function\":\"AcceptBatch\",\"Args\":[\"$B5\"]}" >/dev/null
invoke_2 -c "{\"function\":\"Dispense\",\"Args\":[\"$B5\",\"10\"]}" >/dev/null
HIST=$(peer chaincode query -C pharmachannel -n pharmatrace -c "{\"function\":\"GetBatchHistory\",\"Args\":[\"$B5\"]}" 2>/dev/null || true)
CNT=$(echo "$HIST" | jq 'length' 2>/dev/null || echo 0)
[ "$CNT" -eq 6 ] && pass "T5 Happy path (6 history entries)" || fail "T5 Happy path" "expected 6 history entries, got $CNT"

# T6: Wrong caller
T6_OK=true
set_user pharmacy PharmacyMSP pharmacist peer0.pharmacy.example.com 9051
OUT=$(invoke_2 -c "{\"function\":\"CreateBatch\",\"Args\":[\"T6_ERR1_${RUN_ID}\",\"DrugX\",\"10\",\"2026-12-01\",\"$FUTURE\",\"h\"]}" || true)
echo "$OUT" | grep -q "ERR_ROLE" || T6_OK=false
set_user manufacturer ManufacturerMSP mfgadmin peer0.manufacturer.example.com 7051
OUT=$(invoke_2 -c "{\"function\":\"CreateBatch\",\"Args\":[\"T6_ERR2_${RUN_ID}\",\"DrugX\",\"10\",\"2026-12-01\",\"$FUTURE\",\"h\"]}" || true)
echo "$OUT" | grep -q "ERR_ROLE" || T6_OK=false
set_user manufacturer ManufacturerMSP mfg-officer peer0.manufacturer.example.com 7051
invoke_2 -c "{\"function\":\"CreateBatch\",\"Args\":[\"$B6\",\"DrugX\",\"10\",\"2026-12-01\",\"$FUTURE\",\"h\"]}" >/dev/null
invoke_2 -c "{\"function\":\"TransferBatch\",\"Args\":[\"$B6\",\"DistributorMSP\"]}" >/dev/null
set_user pharmacy PharmacyMSP pharmacist peer0.pharmacy.example.com 9051
OUT=$(invoke_2 -c "{\"function\":\"AcceptBatch\",\"Args\":[\"$B6\"]}" || true)
echo "$OUT" | grep -q "ERR_NOT_OWNER" || T6_OK=false
$T6_OK && pass "T6 Wrong caller" || fail "T6 Wrong caller" "role/owner check failed"

# T7: Recall
set_user regulator RegulatorMSP inspector peer0.regulator.example.com 10051
invoke_2 -c "{\"function\":\"RecallBatch\",\"Args\":[\"$B5\",\"quality issue\"]}" >/dev/null
set_user pharmacy PharmacyMSP pharmacist peer0.pharmacy.example.com 9051
OUT1=$(invoke_2 -c "{\"function\":\"Dispense\",\"Args\":[\"$B5\",\"1\"]}" || true)
OUT2=$(invoke_2 -c "{\"function\":\"TransferBatch\",\"Args\":[\"$B5\",\"DistributorMSP\"]}" || true)
HIST=$(peer chaincode query -C pharmachannel -n pharmatrace -c "{\"function\":\"GetBatchHistory\",\"Args\":[\"$B5\"]}" 2>/dev/null || true)
if echo "$OUT1" | grep -q "ERR_RECALLED" && echo "$OUT2" | grep -q "ERR_RECALLED" && echo "$HIST" | grep -q "quality issue"; then
  pass "T7 Recall"
else
  fail "T7 Recall" "ERR_RECALLED or history missing"
fi

# T8: Limits (insufficient & expiry)
EXP_SOON=$(($(date +%s) + 12))
set_user manufacturer ManufacturerMSP mfg-officer peer0.manufacturer.example.com 7051
invoke_2 -c "{\"function\":\"CreateBatch\",\"Args\":[\"$B8\",\"DrugExp\",\"20\",\"2026-12-01\",\"$EXP_SOON\",\"h\"]}" >/dev/null
invoke_2 -c "{\"function\":\"TransferBatch\",\"Args\":[\"$B8\",\"DistributorMSP\"]}" >/dev/null
set_user distributor DistributorMSP dist-officer peer0.distributor.example.com 8051
invoke_2 -c "{\"function\":\"AcceptBatch\",\"Args\":[\"$B8\"]}" >/dev/null
invoke_2 -c "{\"function\":\"TransferBatch\",\"Args\":[\"$B8\",\"PharmacyMSP\"]}" >/dev/null
set_user pharmacy PharmacyMSP pharmacist peer0.pharmacy.example.com 9051
invoke_2 -c "{\"function\":\"AcceptBatch\",\"Args\":[\"$B8\"]}" >/dev/null
OUT_INS=$(invoke_2 -c "{\"function\":\"Dispense\",\"Args\":[\"$B8\",\"99\"]}" || true)
echo "Waiting 13s for $B8 expiry..."
sleep 13
OUT_EXP=$(invoke_2 -c "{\"function\":\"Dispense\",\"Args\":[\"$B8\",\"1\"]}" || true)
if echo "$OUT_INS" | grep -q "ERR_INSUFFICIENT" && echo "$OUT_EXP" | grep -q "ERR_EXPIRED"; then
  pass "T8 Limits"
else
  fail "T8 Limits" "INSUFFICIENT='$OUT_INS' EXPIRED='$OUT_EXP'"
fi

# T9: Confidential price
PRICE_B64=$(printf '{"amount":98765,"currency":"INR"}' | base64 -w0)
set_user manufacturer ManufacturerMSP mfg-officer peer0.manufacturer.example.com 7051
peer chaincode invoke -o localhost:7050 --ordererTLSHostnameOverride orderer.manufacturer.example.com --tls --cafile "$ORDERER_CA" -C pharmachannel -n pharmatrace --peerAddresses localhost:7051 --tlsRootCertFiles "$P0_MFG_TLS" --waitForEvent --transient "{\"price\":\"$PRICE_B64\"}" -c "{\"function\":\"SetPrice\",\"Args\":[\"$B5\"]}" >/dev/null 2>&1
P_MFG=$(peer chaincode query -C pharmachannel -n pharmatrace -c "{\"function\":\"ReadPrice\",\"Args\":[\"$B5\"]}" 2>&1 || true)
set_user distributor DistributorMSP dist-officer peer0.distributor.example.com 8051
P_DIST=$(peer chaincode query -C pharmachannel -n pharmatrace -c "{\"function\":\"ReadPrice\",\"Args\":[\"$B5\"]}" 2>&1 || true)
set_user pharmacy PharmacyMSP pharmacist peer0.pharmacy.example.com 9051
P_PHARM=$(peer chaincode query -C pharmachannel -n pharmatrace -c "{\"function\":\"ReadPrice\",\"Args\":[\"$B5\"]}" 2>&1 || true)
set_user regulator RegulatorMSP inspector peer0.regulator.example.com 10051
P_REG=$(peer chaincode query -C pharmachannel -n pharmatrace -c "{\"function\":\"ReadPrice\",\"Args\":[\"$B5\"]}" 2>&1 || true)
if echo "$P_MFG" | grep -q "98765" && echo "$P_DIST" | grep -q "98765" && echo "$P_PHARM" | grep -q "ERR_ROLE" && echo "$P_REG" | grep -q "ERR_ROLE"; then
  pass "T9 Confidential price"
else
  fail "T9 Confidential price" "access control mismatch"
fi

# T10: Endorsement policy (single peer endorsement must be invalidated)
set_user manufacturer ManufacturerMSP mfg-officer peer0.manufacturer.example.com 7051
OUT_1P=$(peer chaincode invoke -o localhost:7050 --ordererTLSHostnameOverride orderer.manufacturer.example.com --tls --cafile "$ORDERER_CA" -C pharmachannel -n pharmatrace --peerAddresses localhost:7051 --tlsRootCertFiles "$P0_MFG_TLS" --waitForEvent -c "{\"function\":\"CreateBatch\",\"Args\":[\"$B10\",\"SinglePeer\",\"10\",\"2026-12-01\",\"$FUTURE\",\"h\"]}" 2>&1 || true)
echo "$OUT_1P" | grep -q "ENDORSEMENT_POLICY_FAILURE" && pass "T10 Endorsement policy" || fail "T10 Endorsement policy" "$OUT_1P"

# T11: Fault tolerance
docker stop orderer.regulator.example.com >/dev/null
sleep 3
invoke_2 -c "{\"function\":\"CreateBatch\",\"Args\":[\"$B11_A\",\"BftOk\",\"10\",\"2026-12-01\",\"$FUTURE\",\"h\"]}" >/dev/null
RC_3ORD=$?
docker stop orderer.pharmacy.example.com >/dev/null
sleep 2
timeout 15 peer chaincode invoke -o localhost:7050 --ordererTLSHostnameOverride orderer.manufacturer.example.com --tls --cafile "$ORDERER_CA" -C pharmachannel -n pharmatrace --peerAddresses localhost:7051 --tlsRootCertFiles "$P0_MFG_TLS" --peerAddresses localhost:8051 --tlsRootCertFiles "$P0_DIST_TLS" --waitForEvent -c "{\"function\":\"CreateBatch\",\"Args\":[\"$B11_B\",\"BftFail\",\"10\",\"2026-12-01\",\"$FUTURE\",\"h\"]}" >/dev/null 2>&1
RC_2ORD=$?
docker start orderer.regulator.example.com orderer.pharmacy.example.com >/dev/null
sleep 8
if [ "$RC_3ORD" -eq 0 ] && [ "$RC_2ORD" -ne 0 ]; then
  pass "T11 Fault tolerance"
else
  fail "T11 Fault tolerance" "RC_3ORD=$RC_3ORD RC_2ORD=$RC_2ORD"
fi

# T12: Rich query & CouchDB index
set_user manufacturer ManufacturerMSP mfg-officer peer0.manufacturer.example.com 7051
Q_DRUG=$(peer chaincode query -C pharmachannel -n pharmatrace -c '{"function":"QueryByDrug","Args":["Paracetamol"]}' 2>/dev/null || true)
IDX_OUT=$(curl -s http://admin:adminpw@localhost:5984/pharmachannel_pharmatrace/_index || true)
if echo "$Q_DRUG" | grep -q "$B5" && echo "$IDX_OUT" | grep -q "indexDrug"; then
  pass "T12 Rich query"
else
  fail "T12 Rich query" "query or index missing"
fi

# T13: Operations
T13_ERR=""
for port in 17050 18050 19050 20050 17051 17061 18051 19051 20051; do
  H=$(curl -sf "http://localhost:$port/healthz" || true)
  M=$(curl -sf "http://localhost:$port/metrics" || true)
  grep -qi "OK" <<< "$H" || T13_ERR="$T13_ERR $port/healthz"
  grep -q "^# TYPE" <<< "$M" || T13_ERR="$T13_ERR $port/metrics"
done
[ -z "$T13_ERR" ] && pass "T13 Operations" || fail "T13 Operations" "failed:$T13_ERR"

echo "==============================="
echo "Summary: $PASS_COUNT passed, $FAIL_COUNT failed"
[ "$FAIL_COUNT" -eq 0 ]


echo "==============================="
echo "Summary: $PASS_COUNT passed, $FAIL_COUNT failed"
[ "$FAIL_COUNT" -eq 0 ]