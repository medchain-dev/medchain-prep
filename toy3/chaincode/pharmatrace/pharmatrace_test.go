package main

import (
	"strings"
	"testing"

	"github.com/hyperledger/fabric-chaincode-go/v2/pkg/cid"
	"github.com/hyperledger/fabric-chaincode-go/v2/shim"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type mockStub struct {
	shim.ChaincodeStubInterface
	state       map[string][]byte
	privateData map[string]map[string][]byte
	transient   map[string][]byte
	txTime      int64
}

func newMockStub() *mockStub {
	return &mockStub{
		state:       make(map[string][]byte),
		privateData: make(map[string]map[string][]byte),
		transient:   make(map[string][]byte),
		txTime:      1700000000,
	}
}

func (m *mockStub) GetState(key string) ([]byte, error) { return m.state[key], nil }
func (m *mockStub) PutState(key string, val []byte) error {
	m.state[key] = val
	return nil
}
func (m *mockStub) GetTransient() (map[string][]byte, error) { return m.transient, nil }
func (m *mockStub) PutPrivateData(col, key string, val []byte) error {
	if m.privateData[col] == nil {
		m.privateData[col] = make(map[string][]byte)
	}
	m.privateData[col][key] = val
	return nil
}
func (m *mockStub) GetPrivateData(col, key string) ([]byte, error) {
	if m.privateData[col] == nil {
		return nil, nil
	}
	return m.privateData[col][key], nil
}
func (m *mockStub) GetTxTimestamp() (*timestamppb.Timestamp, error) {
	return &timestamppb.Timestamp{Seconds: m.txTime}, nil
}

type mockIdentity struct {
	cid.ClientIdentity
	mspID string
	attrs map[string]string
}

func (i *mockIdentity) GetMSPID() (string, error) { return i.mspID, nil }
func (i *mockIdentity) GetAttributeValue(name string) (string, bool, error) {
	v, ok := i.attrs[name]
	return v, ok, nil
}

type mockCtx struct {
	stub *mockStub
	id   *mockIdentity
}

func (c *mockCtx) GetStub() shim.ChaincodeStubInterface  { return c.stub }
func (c *mockCtx) GetClientIdentity() cid.ClientIdentity { return c.id }

func assertErrCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), code) {
		t.Fatalf("expected error containing %s, got: %v", code, err)
	}
}

func TestHappyPathAndErrors(t *testing.T) {
	cc := &SmartContract{}
	stub := newMockStub()

	mfgOfficer := &mockCtx{stub, &mockIdentity{mspID: "ManufacturerMSP", attrs: map[string]string{"role": "producer"}}}
	mfgAdmin := &mockCtx{stub, &mockIdentity{mspID: "ManufacturerMSP", attrs: map[string]string{}}}
	distOfficer := &mockCtx{stub, &mockIdentity{mspID: "DistributorMSP", attrs: map[string]string{"role": "distributor"}}}
	pharmacist := &mockCtx{stub, &mockIdentity{mspID: "PharmacyMSP", attrs: map[string]string{"role": "dispenser"}}}
	inspector := &mockCtx{stub, &mockIdentity{mspID: "RegulatorMSP", attrs: map[string]string{"role": "inspector"}}}

	// C1: Role checks
	assertErrCode(t, cc.CreateBatch(pharmacist, "B1", "Amox", 100, "2026-01-01", 1800000000, "hash1"), "ERR_ROLE")
	assertErrCode(t, cc.CreateBatch(mfgAdmin, "B1", "Amox", 100, "2026-01-01", 1800000000, "hash1"), "ERR_ROLE")
	if err := cc.CreateBatch(mfgOfficer, "B1", "Amox", 100, "2026-01-01", 1800000000, "hash1"); err != nil {
		t.Fatalf("CreateBatch failed: %v", err)
	}

	// C2 & C3: Invalid route & wrong acceptor
	assertErrCode(t, cc.TransferBatch(mfgOfficer, "B1", "PharmacyMSP"), "ERR_ROUTE")
	if err := cc.TransferBatch(mfgOfficer, "B1", "DistributorMSP"); err != nil {
		t.Fatalf("TransferBatch failed: %v", err)
	}
	assertErrCode(t, cc.AcceptBatch(pharmacist, "B1"), "ERR_NOT_OWNER")
	if err := cc.AcceptBatch(distOfficer, "B1"); err != nil {
		t.Fatalf("AcceptBatch failed: %v", err)
	}

	// Transfer Distributor -> Pharmacy
	if err := cc.TransferBatch(distOfficer, "B1", "PharmacyMSP"); err != nil {
		t.Fatalf("TransferBatch to Pharmacy failed: %v", err)
	}
	if err := cc.AcceptBatch(pharmacist, "B1"); err != nil {
		t.Fatalf("AcceptBatch by Pharmacy failed: %v", err)
	}

	// C4: Dispense limits & expiry
	assertErrCode(t, cc.Dispense(pharmacist, "B1", 200), "ERR_INSUFFICIENT")
	if err := cc.Dispense(pharmacist, "B1", 10); err != nil {
		t.Fatalf("Dispense failed: %v", err)
	}
	stub.txTime = 1800000005 // past expiry
	assertErrCode(t, cc.Dispense(pharmacist, "B1", 5), "ERR_EXPIRED")

	// C6: Private price
	stub.transient["price"] = []byte(`{"amount":450,"currency":"INR"}`)
	if err := cc.SetPrice(mfgOfficer, "B1"); err != nil {
		t.Fatalf("SetPrice failed: %v", err)
	}
	if p, err := cc.ReadPrice(distOfficer, "B1"); err != nil || !strings.Contains(p, "450") {
		t.Fatalf("Distributor ReadPrice failed: %v %s", err, p)
	}
	_, err := cc.ReadPrice(pharmacist, "B1")
	assertErrCode(t, err, "ERR_ROLE")

	// C5: Recall blocks further actions
	if err := cc.RecallBatch(inspector, "B1", "contamination"); err != nil {
		t.Fatalf("RecallBatch failed: %v", err)
	}
	assertErrCode(t, cc.Dispense(pharmacist, "B1", 1), "ERR_RECALLED")
	assertErrCode(t, cc.TransferBatch(pharmacist, "B1", "DistributorMSP"), "ERR_RECALLED")
	assertErrCode(t, cc.RecallBatch(inspector, "MISSING", "x"), "ERR_NOT_FOUND")
}