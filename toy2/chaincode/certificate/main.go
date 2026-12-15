package main

import (
	"log"
	"os"

	"github.com/hyperledger/fabric-chaincode-go/v2/shim"
	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

func main() {
	cc, err := contractapi.NewChaincode(&CertContract{})
	if err != nil {
		log.Panicf("create chaincode: %v", err)
	}

	// Chaincode-as-a-service mode: the peer connects to this process.
	if addr := os.Getenv("CHAINCODE_SERVER_ADDRESS"); addr != "" {
		server := &shim.ChaincodeServer{
			CCID:     os.Getenv("CHAINCODE_ID"),
			Address:  addr,
			CC:       cc,
			TLSProps: shim.TLSProperties{Disabled: true},
		}
		if err := server.Start(); err != nil {
			log.Panicf("start chaincode server: %v", err)
		}
		return
	}

	// Default mode: the peer builds this code in Docker and launches it.
	if err := cc.Start(); err != nil {
		log.Panicf("start chaincode: %v", err)
	}
}
