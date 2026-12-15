package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/hyperledger/fabric-contract-api-go/v2/contractapi"
)

// Only this organisation may issue or revoke certificates.
const issuerMSP = "UniversityMSP"

// Certificate is the record kept on the ledger. It never holds the student's
// name or the PDF itself: only a pseudonymous reference and a hash.
type Certificate struct {
	CertID     string `json:"certId"`
	StudentRef string `json:"studentRef"` // e.g. hash of roll number, never a name
	Degree     string `json:"degree"`
	Year       int    `json:"year"`
	DocHash    string `json:"docHash"` // hex SHA-256 of (PDF || salt)
	Issuer     string `json:"issuer"`
	IssuedAt   int64  `json:"issuedAt"` // transaction timestamp, Unix seconds
	Revoked    bool   `json:"revoked"`
	RevokeNote string `json:"revokeNote"`
}

// CertContract is the smart contract.
type CertContract struct {
	contractapi.Contract
}

func certKey(ctx contractapi.TransactionContextInterface, certID string) (string, error) {
	return ctx.GetStub().CreateCompositeKey("cert", []string{certID})
}

func requireIssuer(ctx contractapi.TransactionContextInterface) (string, error) {
	msp, err := ctx.GetClientIdentity().GetMSPID()
	if err != nil {
		return "", err
	}
	if msp != issuerMSP {
		return "", fmt.Errorf("ERR_ROLE: %s may not issue or revoke certificates", msp)
	}
	return msp, nil
}

func (c *CertContract) get(ctx contractapi.TransactionContextInterface, certID string) (*Certificate, string, error) {
	key, err := certKey(ctx, certID)
	if err != nil {
		return nil, "", err
	}
	b, err := ctx.GetStub().GetState(key)
	if err != nil {
		return nil, key, err
	}
	if b == nil {
		return nil, key, nil
	}
	var cert Certificate
	if err := json.Unmarshal(b, &cert); err != nil {
		return nil, key, err
	}
	return &cert, key, nil
}

// IssueCertificate records a new certificate. University only.
func (c *CertContract) IssueCertificate(ctx contractapi.TransactionContextInterface,
	certID, studentRef, degree string, year int, docHash string) error {

	msp, err := requireIssuer(ctx)
	if err != nil {
		return err
	}
	if b, err := hex.DecodeString(docHash); err != nil || len(b) != 32 {
		return fmt.Errorf("ERR_HASH: docHash must be 64 hex characters (SHA-256)")
	}
	existing, key, err := c.get(ctx, certID)
	if err != nil {
		return err
	}
	if existing != nil {
		return fmt.Errorf("ERR_EXISTS: certificate %s already issued", certID)
	}
	ts, err := ctx.GetStub().GetTxTimestamp() // never time.Now(): peers must agree
	if err != nil {
		return err
	}
	cert := Certificate{
		CertID: certID, StudentRef: studentRef, Degree: degree, Year: year,
		DocHash: docHash, Issuer: msp, IssuedAt: ts.Seconds,
	}
	b, err := json.Marshal(cert)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(key, b); err != nil {
		return err
	}
	return ctx.GetStub().SetEvent("CertificateIssued", []byte(certID))
}

// RevokeCertificate marks a certificate as revoked. University only.
func (c *CertContract) RevokeCertificate(ctx contractapi.TransactionContextInterface,
	certID, note string) error {

	if _, err := requireIssuer(ctx); err != nil {
		return err
	}
	cert, key, err := c.get(ctx, certID)
	if err != nil {
		return err
	}
	if cert == nil {
		return fmt.Errorf("ERR_NOT_FOUND: %s", certID)
	}
	if cert.Revoked {
		return fmt.Errorf("ERR_ALREADY_REVOKED: %s", certID)
	}
	cert.Revoked = true
	cert.RevokeNote = note
	b, err := json.Marshal(cert)
	if err != nil {
		return err
	}
	if err := ctx.GetStub().PutState(key, b); err != nil {
		return err
	}
	return ctx.GetStub().SetEvent("CertificateRevoked", []byte(certID))
}

// ReadCertificate returns the stored record. Anyone on the channel.
func (c *CertContract) ReadCertificate(ctx contractapi.TransactionContextInterface,
	certID string) (*Certificate, error) {

	cert, _, err := c.get(ctx, certID)
	if err != nil {
		return nil, err
	}
	if cert == nil {
		return nil, fmt.Errorf("ERR_NOT_FOUND: %s", certID)
	}
	return cert, nil
}

// VerifyCertificate is what the employer calls: given the hash of the PDF the
// candidate handed over, it answers VALID, REVOKED, MISMATCH or NOT_FOUND.
func (c *CertContract) VerifyCertificate(ctx contractapi.TransactionContextInterface,
	certID, docHash string) (string, error) {

	cert, _, err := c.get(ctx, certID)
	if err != nil {
		return "", err
	}
	switch {
	case cert == nil:
		return "NOT_FOUND", nil
	case cert.DocHash != docHash:
		return "MISMATCH", nil
	case cert.Revoked:
		return "REVOKED", nil
	default:
		return "VALID", nil
	}
}

// GetAllCertificates lists every certificate (fine for a toy; real systems page results).
func (c *CertContract) GetAllCertificates(ctx contractapi.TransactionContextInterface) ([]*Certificate, error) {
	it, err := ctx.GetStub().GetStateByPartialCompositeKey("cert", []string{})
	if err != nil {
		return nil, err
	}
	defer it.Close()

	certs := []*Certificate{} // empty list, not nil, so the reply is [] rather than empty
	for it.HasNext() {
		kv, err := it.Next()
		if err != nil {
			return nil, err
		}
		var cert Certificate
		if err := json.Unmarshal(kv.Value, &cert); err != nil {
			return nil, err
		}
		certs = append(certs, &cert)
	}
	return certs, nil
}
