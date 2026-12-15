TN=$PWD
export PATH=$TN/../bin:$PATH
export FABRIC_CFG_PATH=$TN/../config/
export CORE_PEER_TLS_ENABLED=true
export ORDERER_CA=$TN/organizations/ordererOrganizations/example.com/tlsca/tlsca.example.com-cert.pem

as_lab() {
  export CORE_PEER_LOCALMSPID=Org1MSP
  export CORE_PEER_ADDRESS=localhost:7051
  export CORE_PEER_TLS_ROOTCERT_FILE=$TN/organizations/peerOrganizations/org1.example.com/tlsca/tlsca.org1.example.com-cert.pem
  export CORE_PEER_MSPCONFIGPATH=$TN/organizations/peerOrganizations/org1.example.com/users/${1:-Admin}@org1.example.com/msp
}

as_insurer() {
  export CORE_PEER_LOCALMSPID=Org2MSP
  export CORE_PEER_ADDRESS=localhost:9051
  export CORE_PEER_TLS_ROOTCERT_FILE=$TN/organizations/peerOrganizations/org2.example.com/tlsca/tlsca.org2.example.com-cert.pem
  export CORE_PEER_MSPCONFIGPATH=$TN/organizations/peerOrganizations/org2.example.com/users/${1:-Admin}@org2.example.com/msp
}

toy_invoke() {
  peer chaincode invoke -o localhost:7050 --ordererTLSHostnameOverride orderer.example.com \
    --tls --cafile "$ORDERER_CA" -C mychannel -n labresult \
    --peerAddresses "$CORE_PEER_ADDRESS" --tlsRootCertFiles "$CORE_PEER_TLS_ROOTCERT_FILE" \
    -c "$1" "${@:2}"
}

toy_query() {
  peer chaincode query -C mychannel -n labresult -c "$1"
}
