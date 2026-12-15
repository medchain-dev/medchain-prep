export TOY2=$PWD
export FABRIC_SAMPLES=${FABRIC_SAMPLES:-$HOME/medchain/fabric-samples}
export PATH=$FABRIC_SAMPLES/bin:$PATH
export FABRIC_CFG_PATH=$FABRIC_SAMPLES/config        # core.yaml for the peer CLI
export CORE_PEER_TLS_ENABLED=true

ORG=$TOY2/organizations
export ORDERER_CA=$ORG/ordererOrganizations/certchain.test/tlsca/tlsca.certchain.test-cert.pem
export ORDERER_ADMIN_CERT=$ORG/ordererOrganizations/certchain.test/orderers/orderer.certchain.test/tls/server.crt
export ORDERER_ADMIN_KEY=$ORG/ordererOrganizations/certchain.test/orderers/orderer.certchain.test/tls/server.key
export UNI_TLS=$ORG/peerOrganizations/university.certchain.test/tlsca/tlsca.university.certchain.test-cert.pem
export EMP_TLS=$ORG/peerOrganizations/employer.certchain.test/tlsca/tlsca.employer.certchain.test-cert.pem

# as_university [Admin|User1]  -> act as the University, through peer0.university (port 7051)
as_university() {
  export CORE_PEER_LOCALMSPID=UniversityMSP
  export CORE_PEER_ADDRESS=localhost:7051
  export CORE_PEER_TLS_ROOTCERT_FILE=$UNI_TLS
  export CORE_PEER_MSPCONFIGPATH=$ORG/peerOrganizations/university.certchain.test/users/${1:-Admin}@university.certchain.test/msp
}

# as_employer [Admin|User1]  -> act as the Employer, through peer0.employer (port 9051)
as_employer() {
  export CORE_PEER_LOCALMSPID=EmployerMSP
  export CORE_PEER_ADDRESS=localhost:9051
  export CORE_PEER_TLS_ROOTCERT_FILE=$EMP_TLS
  export CORE_PEER_MSPCONFIGPATH=$ORG/peerOrganizations/employer.certchain.test/users/${1:-Admin}@employer.certchain.test/msp
}

# cc_invoke '<json>'  -> submit a transaction. The endorsement policy is
# OR('UniversityMSP.peer'), so the proposal always goes to the University's peer,
# whoever the caller is. --waitForEvent returns only after the block commits.
cc_invoke() {
  peer chaincode invoke -o localhost:7050 --tls --cafile "$ORDERER_CA" \
    -C certchannel -n certificate \
    --peerAddresses localhost:7051 --tlsRootCertFiles "$UNI_TLS" \
    --waitForEvent -c "$1"
}

# cc_query '<json>'  -> read-only call on your own organisation's peer
cc_query() {
  peer chaincode query -C certchannel -n certificate -c "$1"
}
