package main

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

const priceCollection = "priceCollection"

// SmartContract implements the PharmaTrace chaincode.
type SmartContract struct {
	contractapi.Contract
}

// Batch represents a medicine batch on the public ledger.
type Batch struct {
	DocType      string `json:"docType"`
	BatchID      string `json:"batchId"`
	Drug         string `json:"drug"`
	Quantity     int    `json:"quantity"`
	MfgDate      string `json:"mfgDate"`
	Expiry       int64  `json:"expiry"`
	QCHash       string `json:"qcHash"`
	Owner        string `json:"owner"`
	PendingOwner string `json:"pendingOwner"`
	Status       string `json:"status"`
	Recalled     bool   `json:"recalled"`
	RecallReason string `json:"recallReason"`
}

// HistoryRecord represents a single historical ledger update for a batch.
type HistoryRecord struct {
	TxID      string `json:"txId"`
	Timestamp string `json:"timestamp"`
	IsDelete  bool   `json:"isDelete"`
	Value     *Batch `json:"value,omitempty"`
}

func requireRole(ctx contractapi.TransactionContextInterface, expectedMSP, expectedRole string) error {
	mspID, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return fmt.Errorf("ERR_ROLE: failed to get MSPID: %v", err)
	}
	if mspID != expectedMSP {
		return fmt.Errorf("ERR_ROLE: caller MSP %s is not %s", mspID, expectedMSP)
	}
	if expectedRole != "" {
		role, found, err := ctx.GetClientIdentity().GetAttributeValue("role")
		if err != nil || !found || role != expectedRole {
			return fmt.Errorf("ERR_ROLE: caller lacks required role=%s", expectedRole)
		}
	}
	return nil
}

func getBatchState(ctx contractapi.TransactionContextInterface, batchID string) (*Batch, error) {
	data, err := ctx.GetStub().GetState(batchID)
	if err != nil {
		return nil, fmt.Errorf("failed to read state: %v", err)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("ERR_NOT_FOUND: batch %s does not exist", batchID)
	}
	var batch Batch
	if err := json.Unmarshal(data, &batch); err != nil {
		return nil, err
	}
	return &batch, nil
}

func saveBatchState(ctx contractapi.TransactionContextInterface, batch *Batch) error {
	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	return ctx.GetStub().PutState(batch.BatchID, data)
}

// CreateBatch (C1): Manufacturer only, role=producer.
func (s *SmartContract) CreateBatch(
	ctx contractapi.TransactionContextInterface,
	batchID string,
	drug string,
	quantity int,
	mfgDate string,
	expiry int64,
	qcHash string,
) error {
	if err := requireRole(ctx, "ManufacturerMSP", "producer"); err != nil {
		return err
	}
	existing, err := ctx.GetStub().GetState(batchID)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return fmt.Errorf("batch %s already exists", batchID)
	}
	if quantity <= 0 {
		return fmt.Errorf("ERR_INSUFFICIENT: quantity must be positive")
	}

	batch := &Batch{
		DocType:  "batch",
		BatchID:  batchID,
		Drug:     drug,
		Quantity: quantity,
		MfgDate:  mfgDate,
		Expiry:   expiry,
		QCHash:   qcHash,
		Owner:    "ManufacturerMSP",
		Status:   "created",
	}
	return saveBatchState(ctx, batch)
}

// TransferBatch (C2): Current owner only. Allowed routes: Manufacturer->Distributor, Distributor->Pharmacy.
func (s *SmartContract) TransferBatch(ctx contractapi.TransactionContextInterface, batchID string, toMSP string) error {
	batch, err := getBatchState(ctx, batchID)
	if err != nil {
		return err
	}
	if batch.Recalled {
		return fmt.Errorf("ERR_RECALLED: batch %s has been recalled", batchID)
	}
	callerMSP, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return fmt.Errorf("ERR_ROLE: %v", err)
	}
	if callerMSP != batch.Owner {
		return fmt.Errorf("ERR_NOT_OWNER: %s is not the owner of %s", callerMSP, batchID)
	}
	if batch.Status == "in transit" {
		return fmt.Errorf("ERR_ROUTE: batch %s is already in transit", batchID)
	}

	validRoute := (batch.Owner == "ManufacturerMSP" && toMSP == "DistributorMSP") ||
		(batch.Owner == "DistributorMSP" && toMSP == "PharmacyMSP")
	if !validRoute {
		return fmt.Errorf("ERR_ROUTE: transfer from %s to %s is not allowed", batch.Owner, toMSP)
	}

	batch.Status = "in transit"
	batch.PendingOwner = toMSP
	return saveBatchState(ctx, batch)
}

// AcceptBatch (C3): Only the organization the batch was sent to.
func (s *SmartContract) AcceptBatch(ctx contractapi.TransactionContextInterface, batchID string) error {
	batch, err := getBatchState(ctx, batchID)
	if err != nil {
		return err
	}
	if batch.Recalled {
		return fmt.Errorf("ERR_RECALLED: batch %s has been recalled", batchID)
	}
	callerMSP, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return fmt.Errorf("ERR_ROLE: %v", err)
	}
	if batch.Status != "in transit" || callerMSP != batch.PendingOwner {
		return fmt.Errorf("ERR_NOT_OWNER: batch %s is not pending acceptance by %s", batchID, callerMSP)
	}

	batch.Owner = callerMSP
	batch.PendingOwner = ""
	batch.Status = "accepted"
	return saveBatchState(ctx, batch)
}

// Dispense (C4): Pharmacy only, role=dispenser, must be owner, checks expiry via tx timestamp.
func (s *SmartContract) Dispense(ctx contractapi.TransactionContextInterface, batchID string, units int) error {
	if err := requireRole(ctx, "PharmacyMSP", "dispenser"); err != nil {
		return err
	}
	batch, err := getBatchState(ctx, batchID)
	if err != nil {
		return err
	}
	if batch.Recalled {
		return fmt.Errorf("ERR_RECALLED: batch %s has been recalled", batchID)
	}
	if batch.Owner != "PharmacyMSP" || batch.Status == "in transit" {
		return fmt.Errorf("ERR_NOT_OWNER: PharmacyMSP does not own batch %s", batchID)
	}

	txTime, err := ctx.GetStub().GetTxTimestamp()
	if err != nil {
		return fmt.Errorf("failed to get tx timestamp: %v", err)
	}
	if txTime.Seconds >= batch.Expiry {
		return fmt.Errorf("ERR_EXPIRED: batch %s expired at %d (tx time %d)", batchID, batch.Expiry, txTime.Seconds)
	}
	if units <= 0 || units > batch.Quantity {
		return fmt.Errorf("ERR_INSUFFICIENT: requested %d units, only %d remaining", units, batch.Quantity)
	}

	batch.Quantity -= units
	return saveBatchState(ctx, batch)
}

// RecallBatch (C5): Regulator only, role=inspector.
func (s *SmartContract) RecallBatch(ctx contractapi.TransactionContextInterface, batchID string, reason string) error {
	if err := requireRole(ctx, "RegulatorMSP", "inspector"); err != nil {
		return err
	}
	batch, err := getBatchState(ctx, batchID)
	if err != nil {
		return err
	}
	batch.Recalled = true
	batch.RecallReason = reason
	batch.Status = "recalled"
	return saveBatchState(ctx, batch)
}

// SetPrice (C6): Manufacturer only, reads price from transient data into private collection.
func (s *SmartContract) SetPrice(ctx contractapi.TransactionContextInterface, batchID string) error {
	if err := requireRole(ctx, "ManufacturerMSP", ""); err != nil {
		return err
	}
	if _, err := getBatchState(ctx, batchID); err != nil {
		return err
	}
	transient, err := ctx.GetStub().GetTransient()
	if err != nil {
		return fmt.Errorf("failed to get transient data: %v", err)
	}
	priceBytes, ok := transient["price"]
	if !ok || len(priceBytes) == 0 {
		return fmt.Errorf("transient key 'price' is required")
	}
	return ctx.GetStub().PutPrivateData(priceCollection, batchID, priceBytes)
}

// ReadPrice (C6): Manufacturer or Distributor only.
func (s *SmartContract) ReadPrice(ctx contractapi.TransactionContextInterface, batchID string) (string, error) {
	callerMSP, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return "", fmt.Errorf("ERR_ROLE: %v", err)
	}
	if callerMSP != "ManufacturerMSP" && callerMSP != "DistributorMSP" {
		return "", fmt.Errorf("ERR_ROLE: %s is not authorized to read price", callerMSP)
	}
	priceBytes, err := ctx.GetStub().GetPrivateData(priceCollection, batchID)
	if err != nil {
		return "", err
	}
	if len(priceBytes) == 0 {
		return "", fmt.Errorf("ERR_NOT_FOUND: no price set for batch %s", batchID)
	}
	return string(priceBytes), nil
}

// GetBatchHistory (C7): Returns all changes to a batch with txId and timestamp.
func (s *SmartContract) GetBatchHistory(ctx contractapi.TransactionContextInterface, batchID string) ([]*HistoryRecord, error) {
	iter, err := ctx.GetStub().GetHistoryForKey(batchID)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var records []*HistoryRecord
	for iter.HasNext() {
		resp, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var batch *Batch
		if !resp.IsDelete && len(resp.Value) > 0 {
			var b Batch
			if err := json.Unmarshal(resp.Value, &b); err == nil {
				batch = &b
			}
		}
		ts := time.Unix(resp.Timestamp.Seconds, int64(resp.Timestamp.Nanos)).UTC().Format(time.RFC3339)
		records = append(records, &HistoryRecord{
			TxID:      resp.TxId,
			Timestamp: ts,
			IsDelete:  resp.IsDelete,
			Value:     batch,
		})
	}
	return records, nil
}

// QueryByDrug (C8): CouchDB rich query backed by indexDrug.
func (s *SmartContract) QueryByDrug(ctx contractapi.TransactionContextInterface, drug string) ([]*Batch, error) {
	drugJSON, err := json.Marshal(drug)
	if err != nil {
		return nil, err
	}
	query := fmt.Sprintf(`{"selector":{"docType":"batch","drug":%s},"use_index":["_design/indexDrugDoc","indexDrug"]}`, string(drugJSON))
	iter, err := ctx.GetStub().GetQueryResult(query)
	if err != nil {
		return nil, err
	}
	defer iter.Close()

	var batches []*Batch
	for iter.HasNext() {
		kv, err := iter.Next()
		if err != nil {
			return nil, err
		}
		var b Batch
		if err := json.Unmarshal(kv.Value, &b); err != nil {
			return nil, err
		}
		batches = append(batches, &b)
	}
	return batches, nil
}

func main() {
	cc, err := contractapi.NewChaincode(&SmartContract{})
	if err != nil {
		panic(fmt.Sprintf("error creating pharmatrace chaincode: %v", err))
	}
	if err := cc.Start(); err != nil {
		panic(fmt.Sprintf("error starting pharmatrace chaincode: %v", err))
	}
}