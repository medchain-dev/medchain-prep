package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hyperledger/fabric-gateway/pkg/client"
	"github.com/hyperledger/fabric-gateway/pkg/identity"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

const (
	channelName   = "mychannel"
	chaincodeName = "labresult"
)

type org struct {
	mspID    string
	domain   string
	endpoint string
	username string
}

var lab = org{
	mspID:    "Org1MSP",
	domain:   "org1.example.com",
	endpoint: "localhost:7051",
	username: "labtech1",
}

var insurer = org{
	mspID:    "Org2MSP",
	domain:   "org2.example.com",
	endpoint: "localhost:9051", 
	username: "User1",
}

func main() {
	if err := run(); err != nil {
		fmt.Println("ERROR:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		usage()
		return nil
	}

	switch {
	case os.Args[1] == "lab" &&
		len(os.Args) == 6 &&
		os.Args[2] == "add":

		reportPath := os.Args[3]
		testType := strings.TrimSpace(os.Args[4])
		patientReference := strings.TrimSpace(os.Args[5])

		if testType == "" {
			return fmt.Errorf("test type cannot be empty")
		}

		if patientReference == "" {
			return fmt.Errorf("patient reference cannot be empty")
		}

		return labAdd(reportPath, testType, patientReference)
//l5 cli for rich query
	case os.Args[1] == "lab" &&
    len(os.Args) == 4 &&
    os.Args[2] == "query":

    testType := strings.TrimSpace(os.Args[3])
    return labQuery(testType)
	///////
	

	case os.Args[1] == "lab" &&
		len(os.Args) == 7 &&
		os.Args[2] == "grant":

		id := strings.TrimSpace(os.Args[3])

		expiry, err := strconv.ParseInt(os.Args[4], 10, 64)
		if err != nil {
			return fmt.Errorf("invalid expiry timestamp: %w", err)
		}

		testType := strings.TrimSpace(os.Args[5])
		patientReference := strings.TrimSpace(os.Args[6])

		if id == "" || testType == "" || patientReference == "" {
			return fmt.Errorf("all grant arguments are required")
		}

		return labGrant(id, expiry, testType, patientReference)

	case os.Args[1] == "lab" &&
		len(os.Args) == 4 &&
		os.Args[2] == "revoke":

		return labRevoke(strings.TrimSpace(os.Args[3]))

	case os.Args[1] == "insurer" &&
		len(os.Args) == 4 &&
		os.Args[2] == "read":

		return insurerRead(strings.TrimSpace(os.Args[3]))

	case os.Args[1] == "insurer" &&
		len(os.Args) == 6 &&
		os.Args[2] == "verify":

		return insurerVerify(
			os.Args[3],
			os.Args[4],
			os.Args[5],
		)

	case os.Args[1] == "listen" &&
		len(os.Args) == 2:

		return listen()

	default:
		usage()
		return nil
	}
}

func usage() {
	fmt.Println("MedChain CLI")
	fmt.Println()
	fmt.Println("Commands:")
	fmt.Println("  go run . lab add <report.pdf> <testType> <patientReference>")
	fmt.Println("  go run . insurer verify <resultID> <report.pdf> <salt>")
	fmt.Println("  go run . listen")
	fmt.Println("  go run . lab grant <resultID> <expiryUnix> <testType> <patientReference>")
	fmt.Println("  go run . lab revoke <resultID>")
	fmt.Println("  go run . insurer read <resultID>") //l4
	fmt.Println("  go run . lab query <testType>") //l5 rich queryies k lie 
}

// SHA256(report bytes + salt text), hexadecimal output.
func hashReport(file, salt string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", fmt.Errorf("cannot read report: %w", err)
	}

	if salt == "" {
		return "", fmt.Errorf("salt cannot be empty")
	}

	h := sha256.New()
	h.Write(data)
	h.Write([]byte(salt))

	return hex.EncodeToString(h.Sum(nil)), nil
}

// Lab submits a new report to Fabric.
func labAdd(file, testType string, patientReference string) error {
	saltBytes := make([]byte, 16)

	if _, err := rand.Read(saltBytes); err != nil {
		return fmt.Errorf("salt generation failed: %w", err)
	}

	salt := hex.EncodeToString(saltBytes)

	hash, err := hashReport(file, salt)
	if err != nil {
		return err
	}

	// Prepare private details
	privateDetails := struct {
		TestType         string `json:"testType"`
		PatientReference string `json:"patientReference"`
	}{
		TestType:         testType,
		PatientReference: patientReference,
	}

	privateJSON, err := json.Marshal(privateDetails)
	if err != nil {
		return fmt.Errorf("failed to encode private details: %w", err)
	} /////

	gw, conn, err := connect(lab)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer gw.Close()

	contract := gw.GetNetwork(channelName).GetContract(chaincodeName)

	// Submit hash as a normal argument and details as transient data
	result, err := contract.Submit(
		"CreateResult",
		client.WithArguments(hash),
		client.WithTransient(map[string][]byte{
			"privateDetails": privateJSON,
		}),
	//	client.WithEndorsingOrganizations("Org1MSP"), ///to resolve endorsement wali error 
		client.WithEndorsingOrganizations("Org1MSP", "Org2MSP"),
	)

	if err != nil {
		return fmt.Errorf("CreateResult transaction failed: %w", err)
	}

	// Chaincode generates and returns the ID.
	resultID := string(result)

	fmt.Println("Report successfully recorded on Fabric!")
	fmt.Println("Result ID :", resultID)
	fmt.Println("Test Type :", testType)
	fmt.Println("Salt      :", salt)
	fmt.Println()
	fmt.Println("IMPORTANT: Save this salt securely.")
	fmt.Println("The insurer will need it to verify the report.")

	return nil
}

//l5 rich qury k liee
func labQuery(testType string) error {
    if testType == "" {
        return fmt.Errorf("test type is required")
    }

    gw, conn, err := connect(lab)
    if err != nil {
        return err
    }
    defer conn.Close()
    defer gw.Close()

    contract := gw.GetNetwork(channelName).GetContract(chaincodeName)

    result, err := contract.EvaluateTransaction(
        "ResultsByType",
        testType,
    )
    if err != nil {
        return fmt.Errorf("ResultsByType query failed: %w", err)
    }

    var results []struct {
        TestType         string `json:"testType"`
        PatientReference string `json:"patientReference"`
        CreatedAt        int64  `json:"createdAt"`
    }

    if err := json.Unmarshal(result, &results); err != nil {
        return fmt.Errorf("failed to decode results: %w", err)
    }

    fmt.Println("MedChain - Lab Results")
    fmt.Println("Test Type:", testType)
    fmt.Println("Results Found:", len(results))

    for i, r := range results {
        fmt.Printf("\nResult %d\n", i+1)
        fmt.Println("Test Type:", r.TestType)
        fmt.Println("Patient Reference:", r.PatientReference)
        fmt.Println("Created At:", r.CreatedAt)
    }

    return nil
}
//same rich query k lie l5 

//l4 lab grant


func labGrant(id string, expiry int64, testType string, patientReference string) error {

    gw, conn, err := connect(lab)
    if err != nil {
        return err
    }
    defer conn.Close()
    defer gw.Close()

    contract := gw.GetNetwork(channelName).GetContract(chaincodeName)

    // Fetch original private details, including createdAt
    output, err := contract.EvaluateTransaction("ResultsByType", testType)
    if err != nil {
        return fmt.Errorf("could not fetch original details: %w", err)
    }

    var results []struct {
        TestType         string `json:"testType"`
        PatientReference string `json:"patientReference"`
        CreatedAt        int64  `json:"createdAt"`
    }

    if err := json.Unmarshal(output, &results); err != nil {
        return err
    }

    var privateJSON []byte
    found := false

    for _, r := range results {
        if r.PatientReference == patientReference {
            privateJSON, err = json.Marshal(r)
            if err != nil {
                return err
            }
            found = true
            break
        }
    }

    if !found {
        return fmt.Errorf("original private details not found")
    }

    _, err = contract.Submit(
        "GrantAccess",
        client.WithArguments(
            id,
            "Org2MSP",
            strconv.FormatInt(expiry, 10),
        ),
        client.WithTransient(map[string][]byte{
            "privateDetails": privateJSON,
        }),
        client.WithEndorsingOrganizations("Org1MSP", "Org2MSP"),
    )

    if err != nil {
        return fmt.Errorf("GrantAccess transaction failed: %w", err)
    }

    fmt.Println("Access successfully granted!")
    fmt.Println("Result ID:", id)
    fmt.Println("Organization:", "Org2MSP")
    fmt.Println("Expiry:", expiry)

    return nil
}


// l4 lab invokeee
func labRevoke(id string) error {
	if id == "" {
		return fmt.Errorf("result ID is required")
	}

	gw, conn, err := connect(lab)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer gw.Close()

	contract := gw.GetNetwork(channelName).GetContract(chaincodeName)

	_, err = contract.Submit(
		"RevokeAccess",
		client.WithArguments(id),
	)
	if err != nil {
		return fmt.Errorf("RevokeAccess failed: %w", err)
	}

	fmt.Println("Access successfully revoked for:", id)
	return nil
} //////////////////

// Insurer recalculates the hash and checks it against the ledger.
func insurerVerify(id, file, salt string) error {
	hash, err := hashReport(file, salt)
	if err != nil {
		return err
	}

	gw, conn, err := connect(insurer)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer gw.Close()

	contract := gw.GetNetwork(channelName).GetContract(chaincodeName)

	out, err := contract.EvaluateTransaction(
		"VerifyResult",
		id,
		hash,
	)
	if err != nil {
		return fmt.Errorf("verification transaction failed: %w", err)
	}

	var verified bool
	if err := json.Unmarshal(bytes.TrimSpace(out), &verified); err != nil {
		return fmt.Errorf("could not decode verification response %q: %w", out, err)
	}

	if verified {
		fmt.Println("GENUINE: Report matches the ledger record.")
	} else {
		fmt.Println("MISMATCH: Report or salt does not match.")
	}

	return nil
}

// l4 insurer read
func insurerRead(id string) error {
	if id == "" {
		return fmt.Errorf("result ID is required")
	}

	gw, conn, err := connect(insurer)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer gw.Close()

	contract := gw.GetNetwork(channelName).GetContract(chaincodeName)

	result, err := contract.EvaluateTransaction("ReadDetails", id)
	if err != nil {
		return fmt.Errorf("ReadDetails failed: %w", err)
	}

	fmt.Println("Private Lab Details:")
	fmt.Println(string(result))
	return nil
}

// Listen for ResultCreated chaincode events.
func listen() error {
	gw, conn, err := connect(insurer)
	if err != nil {
		return err
	}
	defer conn.Close()
	defer gw.Close()

	network := gw.GetNetwork(channelName)

	events, err := network.ChaincodeEvents(
		context.Background(),
		chaincodeName,
	)
	if err != nil {
		return fmt.Errorf("could not subscribe to events: %w", err)
	}

	fmt.Println("Listening for ResultCreated events...")
	fmt.Println("Press Ctrl+C to stop.")

	for ev := range events {
		if ev.EventName == "ResultCreated" {
			fmt.Printf(
				"\nEVENT: %s | Block: %d\n%s\n",
				ev.EventName,
				ev.BlockNumber,
				string(ev.Payload),
			)
		}
	}

	return nil
}

// Connect to the selected organisation's Fabric peer.
func connect(o org) (*client.Gateway, *grpc.ClientConn, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}

	base := filepath.Join(
		home,
		"medchain",
		"fabric-samples",
		"test-network",
		"organizations",
		"peerOrganizations",
		o.domain,
	)

	// Peer TLS certificate.
	tlsPEM, err := os.ReadFile(
		filepath.Join(
			base,
			"peers",
			"peer0."+o.domain,
			"tls",
			"ca.crt",
		),
	)
	if err != nil {
		return nil, nil, err
	}

	tlsCert, err := identity.CertificateFromPEM(tlsPEM)
	if err != nil {
		return nil, nil, err
	}

	pool := x509.NewCertPool()
	pool.AddCert(tlsCert)

	creds := credentials.NewClientTLSFromCert(
		pool,
		"peer0."+o.domain,
	)

	conn, err := grpc.NewClient(
		o.endpoint,
		grpc.WithTransportCredentials(creds),
	)
	if err != nil {
		return nil, nil, err
	}

	// User identity certificate.
	user := filepath.Join(
		base,
		"users",
		o.username+"@"+o.domain,
		"msp",
	)

	certPEM, err := readFirstFile(
		filepath.Join(user, "signcerts"),
	)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}

	cert, err := identity.CertificateFromPEM(certPEM)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}

	id, err := identity.NewX509Identity(o.mspID, cert)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}

	// User private key.
	keyPEM, err := readFirstFile(
		filepath.Join(user, "keystore"),
	)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}

	key, err := identity.PrivateKeyFromPEM(keyPEM)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}

	sign, err := identity.NewPrivateKeySign(key)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}

	gw, err := client.Connect(
		id,
		client.WithSign(sign),
		client.WithClientConnection(conn),
	)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}

	return gw, conn, nil
}

func readFirstFile(dir string) ([]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			return os.ReadFile(filepath.Join(dir, entry.Name()))
		}
	}

	return nil, fmt.Errorf("no file found in %s", dir)
}
