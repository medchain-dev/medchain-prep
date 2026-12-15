package chaincode_test

import (
	"fmt"

	"crypto/sha256"
	"encoding/json"

	"crypto/x509"
	"strings"
	"testing"

	"github.com/hyperledger/fabric-chaincode-go/v2/pkg/cid"
	"google.golang.org/protobuf/types/known/timestamppb"

	// "github.com/hyperledger/fabric-samples/asset-transfer-basic/chaincode-go/chaincode"
	// "github.com/hyperledger/fabric-samples/asset-transfer-basic/chaincode-go/chaincode/mocks"

	"github.com/hyperledger/fabric-protos-go-apiv2/ledger/queryresult"

"github.com/hyperledger/fabric-samples/asset-transfer-basic/chaincode-go/chaincode"
"github.com/hyperledger/fabric-samples/asset-transfer-basic/chaincode-go/chaincode/mocks"
	
)

// type fakeIdentity struct {
// 	msp string
// }

type fakeIdentity struct {
    msp  string
    role string
}  //l5


func (f fakeIdentity) GetMSPID() (string, error) {
	return f.msp, nil
}
func (f fakeIdentity) GetID() (string, error) {
	return "fake-id", nil
}
func (f fakeIdentity) GetAttributeValue(string) (string, bool, error) {
	return "", false, nil
}
// func (f fakeIdentity) AssertAttributeValue(string, string) error {
// 	return nil
// }
func (f fakeIdentity) AssertAttributeValue(attrName, attrValue string) error {
    if attrName != "role" || f.role != attrValue {
        return fmt.Errorf("attribute %s=%s not present", attrName, attrValue)
    }
    return nil
}////l5
func (f fakeIdentity) GetX509Certificate() (*x509.Certificate, error) {
	return nil, nil
}

var _ cid.ClientIdentity = fakeIdentity{}

// setup- create fake context and stub
func setup(msp string) (*mocks.TransactionContext, *mocks.ChaincodeStub) {
	ctx := &mocks.TransactionContext{}
	stub := &mocks.ChaincodeStub{}
	ctx.GetStubReturns(stub)
	//ctx.GetClientIdentityReturns(fakeIdentity{msp: msp})
		role := "insurer"
	if msp == "Org1MSP" {
		role = "labtech"
	}
	ctx.GetClientIdentityReturns(fakeIdentity{msp: msp, role: role})


	stub.GetTxTimestampReturns(&timestamppb.Timestamp{Seconds: 1000}, nil)
	//l4
	stub.GetTransientReturns(map[string][]byte{
		"privateDetails": []byte(`{"testType":"CBC","patientReference":"PAT-001"}`),
	}, nil)
	//l4
	return ctx, stub
}

// ///added somemore checkssss
type fakeIterator struct {
	items []*queryresult.KV
	index int
}

func (f *fakeIterator) HasNext() bool {
	return f.index < len(f.items)
}

func (f *fakeIterator) Next() (*queryresult.KV, error) {
	if !f.HasNext() {
		return nil, fmt.Errorf("no more items")
	}

	item := f.items[f.index]
	f.index++
	return item, nil
}

func (f *fakeIterator) Close() error {
	return nil
}

/////addition completed

func TestCreateResult_LabAllowed(t *testing.T) {
	ctx, stub := setup("Org1MSP")
	s := &chaincode.SmartContract{}

	id, err := s.CreateResult(ctx, "abc123")
	if err != nil {
		t.Fatalf("Lab should be allowed, got: %v", err)
	}

	if id != "R-0002" {
		t.Fatalf("expected R-0002, got %s", id)
	}

	if stub.PutStateCallCount() != 2 {
		t.Fatalf("expected 2 PutState calls, got %d", stub.PutStateCallCount())
	}
}

func TestCreateResult_InsurerRejected(t *testing.T) {
	ctx, stub := setup("Org2MSP")
	s := &chaincode.SmartContract{}

	_, err := s.CreateResult(ctx, "abc123")
	if err == nil || !strings.Contains(err.Error(), "ERR_ROLE") {
		t.Fatalf("expected ERR_ROLE, got: %v", err)
	}
	if stub.PutStateCallCount() != 0 {
		t.Fatalf("nothing should be written when rejected")
	}
}

func TestCreateResult_Duplicate(t *testing.T) {
	ctx, stub := setup("Org1MSP")

	stub.GetStateReturnsOnCall(0, nil, nil)
	stub.GetStateReturnsOnCall(1, []byte(`{"id":"R-0002"}`), nil)

	s := &chaincode.SmartContract{}

	_, err := s.CreateResult(ctx, "abc123")
	if err == nil || !strings.Contains(err.Error(), "ERR_EXISTS") {
		t.Fatalf("expected ERR_EXISTS, got: %v", err)
	}
}

func TestVerifyResult(t *testing.T) {
	ctx, stub := setup("Org2MSP")
	stub.GetStateReturns([]byte(`{"id":"R-0001","resultHash":"abc123"}`), nil)
	s := &chaincode.SmartContract{}

	ok, err := s.VerifyResult(ctx, "R-0001", "abc123")
	if err != nil || !ok {
		t.Fatalf("matching hash should be true, got %v, %v", ok, err)
	}
	ok, err = s.VerifyResult(ctx, "R-0001", "WRONG")
	if err != nil || ok {
		t.Fatalf("wrong hash should be false, got %v, %v", ok, err)
	}
}

func TestVerifyResult_NotFound(t *testing.T) {
	ctx, _ := setup("Org2MSP") // GetState default: nil -> not found
	s := &chaincode.SmartContract{}

	_, err := s.VerifyResult(ctx, "R-9999", "abc")
	if err == nil || !strings.Contains(err.Error(), "ERR_NOT_FOUND") {
		t.Fatalf("expected ERR_NOT_FOUND, got: %v", err)
	}
}

// /adddition --test
func TestGetAllResults_Success(t *testing.T) {
	ctx, stub := setup("Org1MSP")

	iterator := &fakeIterator{
		items: []*queryresult.KV{
			{
				Key:   "result~R-0001",
				Value: []byte(`{"id":"R-0001","testType":"CBC","resultHash":"abc123"}`),
			},
			{
				Key:   "result~R-0002",
				Value: []byte(`{"id":"R-0002","testType":"LFT","resultHash":"xyz123"}`),
			},
		},
	}

	stub.GetStateByRangeReturns(iterator, nil)

	s := &chaincode.SmartContract{}
	results, err := s.GetAllResults(ctx)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
}

func TestGetAllResults_Empty(t *testing.T) {
	ctx, stub := setup("Org1MSP")

	iterator := &fakeIterator{
		items: []*queryresult.KV{},
	}

	stub.GetStateByRangeReturns(iterator, nil)

	s := &chaincode.SmartContract{}
	results, err := s.GetAllResults(ctx)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if len(results) != 0 {
		t.Fatalf("expected 0 results, got %d", len(results))
	}
}

func TestGetAllResults_InvalidJSON(t *testing.T) {
	ctx, stub := setup("Org1MSP")

	iterator := &fakeIterator{
		items: []*queryresult.KV{
			{
				Key:   "result~R-0001",
				Value: []byte(`invalid-json`),
			},
		},
	}

	stub.GetStateByRangeReturns(iterator, nil)

	s := &chaincode.SmartContract{}
	_, err := s.GetAllResults(ctx)

	if err == nil {
		t.Fatal("expected JSON unmarshal error")
	}
}

////addition completed

// //for level 4 -----------------------------------

func TestReadDetails_Success(t *testing.T) {
	ctx, stub := setup("Org2MSP")
	s := &chaincode.SmartContract{}

	// 1. Valid access grant
	stub.GetStateReturns([]byte(
		`{"resultId":"R-0001","org":"Org2MSP","expiry":2000,"revoked":false}`,
	), nil)

	// 2. Private data
	privateJSON := []byte(
		`{"testType":"CBC","patientReference":"PAT-001"}`,
	)

	stub.GetPrivateDataReturns(privateJSON, nil)

	// 3. Generate expected canonical JSON
	var testDetails chaincode.PrivateLabDetails

	if err := json.Unmarshal(privateJSON, &testDetails); err != nil {
		t.Fatal(err)
	}

	canonicalJSON, err := json.Marshal(testDetails)
	if err != nil {
		t.Fatal(err)
	}

	// 4. Mock ledger hash using canonical JSON
	hash := sha256.Sum256(canonicalJSON)
	stub.GetPrivateDataHashReturns(hash[:], nil)

	// 5. Call ReadDetails
	details, err := s.ReadDetails(ctx, "R-0001")

	if err != nil {
		t.Fatalf("expected access, got error: %v", err)
	}

	// 6. Verify returned details
	if details.TestType != "CBC" {
		t.Fatalf("expected CBC, got %s", details.TestType)
	}

	if details.PatientReference != "PAT-001" {
		t.Fatalf("expected PAT-001, got %s", details.PatientReference)
	}
}


func TestReadDetails_Expired(t *testing.T) {
	ctx, stub := setup("Org2MSP")
	s := &chaincode.SmartContract{}

	// Expiry 999, current time 1000
	stub.GetStateReturns([]byte(
		`{"resultId":"R-0001","org":"Org2MSP","expiry":999,"revoked":false}`,
	), nil)

	_, err := s.ReadDetails(ctx, "R-0001")

	if err == nil || !strings.Contains(err.Error(), "ERR_ACCESS_EXPIRED") {
		t.Fatalf("expected ERR_ACCESS_EXPIRED, got: %v", err)
	}
}

func TestReadDetails_Revoked(t *testing.T) {
	ctx, stub := setup("Org2MSP")
	s := &chaincode.SmartContract{}

	stub.GetStateReturns([]byte(
		`{"resultId":"R-0001","org":"Org2MSP","expiry":2000,"revoked":true}`,
	), nil)

	_, err := s.ReadDetails(ctx, "R-0001")

	if err == nil || !strings.Contains(err.Error(), "ERR_ACCESS_REVOKED") {
		t.Fatalf("expected ERR_ACCESS_REVOKED, got: %v", err)
	}
}


func TestGrantAccess_Success(t *testing.T) {
    ctx, stub := setup("Org1MSP")
    s := &chaincode.SmartContract{}

    id := "R-0001"
    details := chaincode.PrivateLabDetails{
        TestType:         "CBC",
        PatientReference: "PAT-001",
    }

    privateJSON, _ := json.Marshal(details)
    hash := sha256.Sum256(privateJSON)

    stub.GetStateReturns([]byte(`{"id":"R-0001"}`), nil)
    stub.GetPrivateDataHashReturns(hash[:], nil)

    err := s.GrantAccess(ctx, id, "Org2MSP", 2000)

    if err != nil {
        t.Fatalf("expected access grant success, got: %v", err)
    }

    if stub.PutPrivateDataCallCount() != 1 {
        t.Fatalf("expected 1 private data write, got %d", stub.PutPrivateDataCallCount())
    }

    collection, key, _ := stub.PutPrivateDataArgsForCall(0)

    if collection != "_implicit_org_Org2MSP" {
        t.Fatalf("wrong collection: %s", collection)
    }

    if key != "details~R-0001" {
        t.Fatalf("wrong key: %s", key)
    }
}

func TestCreateResult_NoLabtechRole(t *testing.T) {
	ctx, stub := setup("Org1MSP")
	ctx.GetClientIdentityReturns(fakeIdentity{msp: "Org1MSP", role: "viewer"})
	s := &chaincode.SmartContract{}

	_, err := s.CreateResult(ctx, "abc123")
	if err == nil || !strings.Contains(err.Error(), "ERR_ROLE") {
		t.Fatalf("expected ERR_ROLE for non-labtech role, got: %v", err)
	}
	if stub.PutStateCallCount() != 0 {
		t.Fatalf("nothing should be written when rejected")
	}
}

func TestRevokeAccess_Success(t *testing.T) {
	ctx, stub := setup("Org1MSP")
	s := &chaincode.SmartContract{}

	stub.GetStateReturns([]byte(`{"resultId":"R-0001","org":"Org2MSP","expiry":2000,"revoked":false}`), nil)

	if err := s.RevokeAccess(ctx, "R-0001"); err != nil {
		t.Fatalf("expected revoke success, got: %v", err)
	}
	if stub.PutStateCallCount() != 1 {
		t.Fatalf("expected 1 PutState call, got %d", stub.PutStateCallCount())
	}
	_, updatedBytes := stub.PutStateArgsForCall(0)
	var grant chaincode.AccessGrant
	if err := json.Unmarshal(updatedBytes, &grant); err != nil {
		t.Fatal(err)
	}
	if !grant.Revoked {
		t.Fatalf("expected grant.Revoked to be true")
	}
}

func TestRevokeAccess_InsurerRejected(t *testing.T) {
	ctx, _ := setup("Org2MSP")
	s := &chaincode.SmartContract{}

	err := s.RevokeAccess(ctx, "R-0001")
	if err == nil || !strings.Contains(err.Error(), "ERR_ROLE") {
		t.Fatalf("expected ERR_ROLE, got: %v", err)
	}
}

func TestResultsByType_Success(t *testing.T) {
	ctx, stub := setup("Org1MSP")
	s := &chaincode.SmartContract{}

	iterator := &fakeIterator{
		items: []*queryresult.KV{
			{
				Key:   "details~R-0001",
				Value: []byte(`{"testType":"CBC","patientReference":"P-001","createdAt":1000}`),
			},
		},
	}
	stub.GetPrivateDataQueryResultReturns(iterator, nil)

	results, err := s.ResultsByType(ctx, "CBC")
	if err != nil {
		t.Fatalf("expected no error, got: %v", err)
	}
	if len(results) != 1 || results[0].TestType != "CBC" || results[0].PatientReference != "P-001" {
		t.Fatalf("unexpected results: %+v", results)
	}
}

func TestResultsByType_EmptyTestType(t *testing.T) {
	ctx, _ := setup("Org1MSP")
	s := &chaincode.SmartContract{}

	_, err := s.ResultsByType(ctx, "")
	if err == nil || !strings.Contains(err.Error(), "ERR_VALIDATION") {
		t.Fatalf("expected ERR_VALIDATION, got: %v", err)
	}
}