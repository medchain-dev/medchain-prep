package chaincode

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

type SmartContract struct {
	contractapi.Contract
}

type LabResult struct {
	ID string `json:"id"`
	// TestType   string `json:"testType"` // yhis is remoived for level4
	ResultHash string `json:"resultHash"` //sha256 = report + salt,,,hex
	LabMsp     string `json:"labMsp"`
	CreatedAt  int64  `json:"createdAt"`
}

//level 4

type PrivateLabDetails struct {
	TestType         string `json:"testType"`
	PatientReference string `json:"patientReference"`
	CreatedAt        int64  `json:"createdAt"`
}

type AccessGrant struct {
	ResultID string `json:"resultId"`
	Org      string `json:"org"`
	Expiry   int64  `json:"expiry"`
	Revoked  bool   `json:"revoked"`
}

//Create Result

func (s *SmartContract) CreateResult(
	ctx contractapi.TransactionContextInterface,
	resultHash string,
) (string, error) {

	// 1. Verify caller identity
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return "", err
	}

		// 2. Only Lab organization can create results
	if msp != "Org1MSP" {
		return "", fmt.Errorf("ERR_ROLE: %s may not create results", msp)
	}

	// 3. CA attribute-based role verification ///level5
	if err := ctx.GetClientIdentity().AssertAttributeValue("role", "labtech"); err != nil {
		return "", fmt.Errorf("ERR_ROLE: only labtech can create results: %w", err)
	}

	// 3. Read private details from transient data////level 4 k lie
	transientMap, err := ctx.GetStub().GetTransient()
	if err != nil {
		return "", err
	}

	privateBytes, exists := transientMap["privateDetails"]
	if !exists || len(privateBytes) == 0 {
		return "", fmt.Errorf("ERR_PRIVATE_DATA: privateDetails missing")
	}

	var details PrivateLabDetails
	if err := json.Unmarshal(privateBytes, &details); err != nil {
		return "", fmt.Errorf("invalid private details: %v", err)
	}

	if details.TestType == "" || details.PatientReference == "" {
		return "", fmt.Errorf("ERR_VALIDATION: testType and patientReference are required")
	}

	//l5
    //l5

	// 4. Read counter from ledger
	counterBytes, err := ctx.GetStub().GetState("resultCounter")
	if err != nil {
		return "", fmt.Errorf("failed to read result counter: %v", err)
	}

	counter := 1
	if counterBytes != nil {
		counter, err = strconv.Atoi(string(counterBytes))
		if err != nil {
			return "", fmt.Errorf("invalid result counter: %v", err)
		}
	}

	// 5. Generate ID
	counter++
	id := fmt.Sprintf("R-%04d", counter)

	// 6. Check duplicate ID
	resultKey := "result~" + id
	exists, err = s.ResultExists(ctx, id)
	if err != nil {
		return "", err
	}
	if exists {
		return "", fmt.Errorf("ERR_EXISTS: %s", id)
	}

	// 7. Get transaction timestamp
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return "", err
	}

	// L5: Store timestamp in private details
	details.CreatedAt = ts.Seconds

	// 8. Save private details in Org1-only collection
	privateJSON, err := json.Marshal(details)
	if err != nil {
		return "", err
	}

	if err := ctx.GetStub().PutPrivateData(
		"labPrivate",
		"details~"+id,
		privateJSON,
	); err != nil {
		return "", fmt.Errorf("failed to save private details: %v", err)
	}

	// 9. Create public result metadata
	r := LabResult{
		ID:         id,
		ResultHash: resultHash,
		LabMsp:     msp,
		CreatedAt:  ts.Seconds,
	}

	publicJSON, err := json.Marshal(r)
	if err != nil {
		return "", err
	}

	// 10. Save public result
	if err := ctx.GetStub().PutState(resultKey, publicJSON); err != nil {
		return "", err
	}

	// 11. Save updated counter
	if err := ctx.GetStub().PutState(
		"resultCounter",
		[]byte(strconv.Itoa(counter)),
	); err != nil {
		return "", err
	}

	// 12. Emit event containing only public metadata
	if err := ctx.GetStub().SetEvent("ResultCreated", publicJSON); err != nil {
		return "", err
	}

	return id, nil
}

////grant access = l4

// Grant access to an organization until the specified expiry time.
func (s *SmartContract) GrantAccess(
	ctx contractapi.TransactionContextInterface,
	id string,
	org string,
	expiry int64,
) error {

	// 1. Only Lab can grant access
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return err
	}

	if msp != "Org1MSP" {
		return fmt.Errorf("ERR_ROLE: only Lab can grant access")
	}

	// 2. Only Org2 is allowed as the recipient
	if org != "Org2MSP" {
		return fmt.Errorf("ERR_ORG: unsupported organization %s", org)
	}

	// 3. Check whether result exists
	exists, err := s.ResultExists(ctx, id)
	if err != nil {
		return err
	}

	if !exists {
		return fmt.Errorf("ERR_NOT_FOUND: %s", id)
	}

	// 4. Check expiry against Fabric transaction time
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return err
	}

	if expiry <= ts.Seconds {
		return fmt.Errorf("ERR_EXPIRY: expiry must be in the future")
	}

	// 5. Get private details from transient data
	transientMap, err := ctx.GetStub().GetTransient()
	if err != nil {
		return err
	}

	privateBytes, exists := transientMap["privateDetails"]
	if !exists || len(privateBytes) == 0 {
		return fmt.Errorf("ERR_PRIVATE_DATA: privateDetails missing")
	}

	var details PrivateLabDetails
	if err := json.Unmarshal(privateBytes, &details); err != nil {
		return fmt.Errorf("invalid private details: %v", err)
	}

	// Convert to the same JSON format used in CreateResult
	privateJSON, err := json.Marshal(details)
	if err != nil {
		return err
	}

	// 6. Get original private data hash from Org1 collection
	originalHash, err := ctx.GetStub().GetPrivateDataHash(
		"labPrivate",
		"details~"+id,
	)
	if err != nil {
		return fmt.Errorf("failed to get original private hash: %v", err)
	}

	if originalHash == nil {
		return fmt.Errorf("ERR_PRIVATE_DATA: original details not found")
	}

	// 7. Verify received details
	receivedHash := sha256.Sum256(privateJSON)

	if !bytes.Equal(originalHash, receivedHash[:]) {
		return fmt.Errorf("ERR_HASH_MISMATCH: private data verification failed")
	}

	// 8. Share verified details with Org2
	collection := "_implicit_org_" + org

	if err := ctx.GetStub().PutPrivateData(
		collection,
		"details~"+id,
		privateJSON,
	); err != nil {
		return fmt.Errorf("failed to share private details: %v", err)
	}

	// 5. Create access grant
	grant := AccessGrant{
		ResultID: id,
		Org:      org,
		Expiry:   expiry,
		Revoked:  false,
	}

	grantBytes, err := json.Marshal(grant)
	if err != nil {
		return err
	}

	// 6. Save grant on ledger
	grantKey := "grant~" + id + "~" + org

	if err := ctx.GetStub().PutState(grantKey, grantBytes); err != nil {
		return err
	}

	return nil
}

////grantaccess end l4

// /revoke aacess start l4
func (s *SmartContract) RevokeAccess(
	ctx contractapi.TransactionContextInterface,
	id string,
) error {

	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return err
	}

	if msp != "Org1MSP" {
		return fmt.Errorf("ERR_ROLE: only Lab can revoke access")
	}

	grantKey := "grant~" + id + "~Org2MSP"

	grantBytes, err := ctx.GetStub().GetState(grantKey)
	if err != nil {
		return fmt.Errorf("failed to read access grant: %w", err)
	}

	if grantBytes == nil {
		return fmt.Errorf("ERR_GRANT_NOT_FOUND: no access grant for %s", id)
	}

	var grant AccessGrant
	if err := json.Unmarshal(grantBytes, &grant); err != nil {
		return err
	}

	grant.Revoked = true

	updatedGrant, err := json.Marshal(grant)
	if err != nil {
		return err
	}

	return ctx.GetStub().PutState(grantKey, updatedGrant)
}

///revoke access end l4

// read details l4

// ReadDetails L4 + L5
func (s *SmartContract) ReadDetails(
	ctx contractapi.TransactionContextInterface,
	id string,
) (*PrivateLabDetails, error) {

	// 1. Verify user identity
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return nil, err
	}

	if msp != "Org2MSP" {
		return nil, fmt.Errorf("ERR_ROLE: only Org2 can read shared details")
	}

	// 2. Check access grant
	grantKey := "grant~" + id + "~" + msp

	grantBytes, err := ctx.GetStub().GetState(grantKey)
	if err != nil {
		return nil, fmt.Errorf("failed to read access grant: %w", err)
	}

	if grantBytes == nil {
		return nil, fmt.Errorf("ERR_ACCESS_DENIED: no access grant found")
	}

	var grant AccessGrant
	if err := json.Unmarshal(grantBytes, &grant); err != nil {
		return nil, err
	}

	// 3. Check whether access is revoked
	if grant.Revoked {
		return nil, fmt.Errorf("ERR_ACCESS_REVOKED: access has been revoked")
	}

	// 4. Check access expiry
	ts, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return nil, err
	}

	if ts.Seconds >= grant.Expiry {
		return nil, fmt.Errorf("ERR_ACCESS_EXPIRED: access has expired")
	}

	// 5. Fetch private data
	privateBytes, err := ctx.GetStub().GetPrivateData(
		"_implicit_org_Org2MSP",
		"details~"+id,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to read private details: %w", err)
	}

	if privateBytes == nil {
		return nil, fmt.Errorf("ERR_PRIVATE_DATA_NOT_FOUND: shared details not found")
	}

	// 6. Deserialize private data
	var details PrivateLabDetails

	if err := json.Unmarshal(privateBytes, &details); err != nil {
		return nil, fmt.Errorf("ERR_JSON: %w", err)
	}

	// 7. Recreate canonical JSON
	canonicalJSON, err := json.Marshal(details)
	if err != nil {
		return nil, fmt.Errorf("ERR_JSON: %w", err)
	}

	// 8. Get expected hash from ledger
	expectedHash, err := ctx.GetStub().GetPrivateDataHash(
		"_implicit_org_Org2MSP",
		"details~"+id,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to get private data hash: %w", err)
	}

	// 9. Calculate actual hash
	actualHash := sha256.Sum256(canonicalJSON)

	// 10. Verify integrity
	if !bytes.Equal(expectedHash, actualHash[:]) {
		return nil, fmt.Errorf(
			"ERR_INTEGRITY: expected=%x actual=%x",
			expectedHash,
			actualHash[:],
		)
	}

	return &details, nil
}


//readdetails l4


//l5 
// ResultsByType returns private lab results of a given type
// created during the current month.
func (s *SmartContract) ResultsByType(
    ctx contractapi.TransactionContextInterface,
    testType string,
) ([]PrivateLabDetails, error) {

    if testType == "" {
        return nil, fmt.Errorf("ERR_VALIDATION: testType is required")
    }

    // Get Fabric transaction timestamp
    ts, err := ctx.GetStub().GetTxTimestamp()
    if err != nil {
        return nil, err
    }

    now := time.Unix(ts.Seconds, int64(ts.Nanos)).UTC()

    // Calculate current month's boundaries
    start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
    end := start.AddDate(0, 1, 0)

    query := fmt.Sprintf(
        `{"selector":{"testType":%q,"createdAt":{"$gte":%d,"$lt":%d}}}`,
        testType,
        start.Unix(),
        end.Unix(),
    )

    resultsIterator, err := ctx.GetStub().GetPrivateDataQueryResult(
        "labPrivate",
        query,
    )
    if err != nil {
        return nil, fmt.Errorf("failed to query private results: %w", err)
    }
    defer resultsIterator.Close()

    var results []PrivateLabDetails

    for resultsIterator.HasNext() {
        queryResult, err := resultsIterator.Next()
        if err != nil {
            return nil, err
        }

        var details PrivateLabDetails
        if err := json.Unmarshal(queryResult.Value, &details); err != nil {
            return nil, err
        }

        results = append(results, details)
    }

    return results, nil
}
//l5 

// Read Result
func (s *SmartContract) ReadResult(ctx contractapi.TransactionContextInterface,
	id string) (*LabResult, error) {

	b, err := ctx.GetStub().GetState("result~" + id)
	if err != nil {
		return nil, err
	}
	if b == nil {
		return nil, fmt.Errorf("ERR_NOT_FOUND: %s", id)
	}
	var r LabResult
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// Result exists
func (s *SmartContract) ResultExists(ctx contractapi.TransactionContextInterface,
	id string) (bool, error) {
	b, err := ctx.GetStub().GetState("result~" + id)
	if err != nil {
		return false, err
	}
	return b != nil, nil
}

// get all results
func (s *SmartContract) GetAllResults(ctx contractapi.TransactionContextInterface) ([]*LabResult, error) {
	iter, err := ctx.GetStub().GetStateByRange("result~", "result~\uffff")
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var results []*LabResult
	for iter.HasNext() {
		kv, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var r LabResult
		if err := json.Unmarshal(kv.Value, &r); err != nil {
			return nil, err
		}
		results = append(results, &r)
	}
	return results, nil
}

// level 02 - verify result////level4 me chnage
func (s *SmartContract) VerifyResult(ctx contractapi.TransactionContextInterface,
	id, reportHash string) (bool, error) {

	// Step 1: Verify organisation identity
	mspID, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return false, fmt.Errorf("failed to get client MSP ID: %v", err)
	}

	// Step 2: Only Insurer (Org2MSP) can verify
	if mspID != "Org2MSP" {
		return false, fmt.Errorf("access denied: only Insurer can verify reports")
	}

	// Step 3: Fetch report from ledger
	b, err := ctx.GetStub().GetState("result~" + id)
	if err != nil {
		return false, err
	}
	if b == nil {
		return false, fmt.Errorf("ERR_NOT_FOUND: %s", id)
	}

	// Step 4: Compare report hash
	var r LabResult
	if err := json.Unmarshal(b, &r); err != nil {
		return false, err
	}

	return r.ResultHash == reportHash, nil
}
