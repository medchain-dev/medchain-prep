# MedChain Prep — Hyperledger Fabric Engineering & Toy Projects

This repository consolidates the three progressive Hyperledger Fabric engineering exercises (**Toy 1: LabLedger**, **Toy 2: CertChain**, **Toy 3: PharmaTrace**) built as the technical foundation and reference documentation for **MedChain**.

```text
medchain-prep/
├── README.md       # Hyperledger Fabric learnings + Toy 1–3 documentation
├── .gitignore      # Excludes vendor/, compiled binaries, crypto material & channel artifacts
├── toy1/           # LabLedger: Chaincode, unit tests, PDC, CA attributes & Gateway CLI
├── toy2/           # CertChain: Custom 2-org Fabric network from scratch (Raft + cryptogen)
└── toy3/           # PharmaTrace: 4-org SmartBFT network, Fabric CA, CouchDB & automated tests
```

---

## 1. What I Learned in Hyperledger Fabric

### 1.1 Execute–Order–Validate (EOV) Architecture
Unlike permissionless blockchains (e.g., Ethereum) that use an *order–execute* model, Hyperledger Fabric uses **Execute–Order–Validate**:
1. **Execute (Endorsement):** A client sends a transaction proposal to endorsing peers. Each endorsing peer simulates the chaincode against its current world state and returns a signed **Read/Write (RW) set** — nothing is committed yet.
2. **Order:** The client collects the required endorsements (matching the chaincode's endorsement policy) and submits them to the **Ordering Service**, which orders transactions into blocks without executing them.
3. **Validate & Commit:** Every peer receives the block, validates endorsement signatures and MVCC (Multi-Version Concurrency Control) read-set versions, marks invalid transactions, and commits valid writes to the ledger and world state.

**Why this matters:** Chaincode must be **deterministic** so all endorsing peers produce identical RW sets (e.g., always use `ctx.GetStub().GetTxTimestamp()`, never `time.Now()` or random numbers inside chaincode).

---

### 1.2 Core Components & Their Roles

| Component | Purpose |
| :--- | :--- |
| **Peer** | Hosts ledgers and smart contracts (chaincode), endorses proposals, and validates/commits blocks. |
| **Anchor Peer** | Designated peer per organization used for cross-organization gossip discovery and private data dissemination. |
| **Orderer** | Orders transactions into blocks and distributes blocks to peers. Supports **Raft** (CFT) and **SmartBFT** (BFT in Fabric v3.x). |
| **State DB (CouchDB)** | Optional JSON document state database enabling rich Mango queries (`GetQueryResult` / `GetPrivateDataQueryResult`) and packaged indexes (`META-INF/statedb/couchdb/...`). |
| **MSP (Membership Service Provider)** | Maps cryptographic identities (X.509 certificates) to organization roles (`admin`, `peer`, `orderer`, `client` via `NodeOUs`). |
| **Fabric CA** | Production Certificate Authority for registering/enrolling identities and embedding custom attributes (e.g., `role=labtech:ecert`) for Attribute-Based Access Control (ABAC). |
| **Channel** | Private, isolated ledger shared by a specific subset of organizations, governed by `configtx.yaml`. |
| **Chaincode** | Business logic (Go) deployed via the Fabric lifecycle (`package` → `install` → `approveformyorg` → `checkcommitreadiness` → `commit`). |
| **Private Data Collection (PDC)** | Keeps sensitive payloads off the public channel ledger; peers in authorized orgs store data in a private side-DB while only a SHA-256 hash is committed on-chain. |
| **Fabric Gateway SDK** | Client SDK (`github.com/hyperledger/fabric-gateway/pkg/client`) that handles gRPC connections, proposal endorsement, ordering submission, and chaincode event listening. |

---

### 1.3 Policies, Security & Access Control Layers
- **Channel & Lifecycle Policies (`configtx.yaml`):** `ImplicitMeta` rules (`MAJORITY Admins`, `ANY Writers`) govern who can modify channel config or approve chaincode definitions.
- **Endorsement Policies (`--signature-policy`):** Define which organizations' peers must simulate and sign a transaction (e.g., `OR('UniversityMSP.peer')` or `OutOf(2, 'ManufacturerMSP.peer', 'DistributorMSP.peer', 'PharmacyMSP.peer')`). Violations are caught at validation time with `ENDORSEMENT_POLICY_FAILURE`.
- **Contract-Level Checks:** Inside chaincode, `GetClientIdentity().GetMSPID()` and `AssertAttributeValue("role", ...)` enforce fine-grained organization and role authorization, returning coded errors (e.g., `ERR_ROLE`).
- **Off-Chain Privacy Pattern:** Store only salted SHA-256 commitments (`SHA256(file || salt)`) on-chain, pass sensitive fields via **Transient Data** (`GetTransient()`), and share private records selectively via PDCs or `_implicit_org_<MSP>` collections.

---

## 2. Toy 1: LabLedger (`toy1/`)

### Scenario
A diagnostic lab (`Org1MSP`) records proof of lab test reports on `mychannel` without putting raw PDFs on-chain. An insurer (`Org2MSP`) verifies report authenticity and can view private test details only within a lab-granted, time-bound consent window.

### Key Progression & Features Implemented
1. **Core Contract & Determinism:** `CreateResult`, `ReadResult`, `ResultExists`, `GetAllResults` using `GetTxTimestamp()`.
2. **Identity & Unit Testing:** MSP check (`Org1MSP` only for `CreateResult`), `VerifyResult`, coded errors (`ERR_ROLE`, `ERR_EXISTS`, `ERR_NOT_FOUND`), and mocked unit tests (`smartcontract_test.go`).
3. **Fabric Gateway Go Client (`toy1/client/`):** CLI supporting `lab add` (salted SHA-256 hash), `insurer verify`, and real-time `ResultCreated` event listening.
4. **Private Data & Consent:** `labPrivate` collection (`collections_config.json`), transient `privateDetails`, `GrantAccess(id, org, expiry)`, `RevokeAccess(id)`, and `ReadDetails(id)` sharing verified data into `_implicit_org_Org2MSP` with hash integrity verification.
5. **CA Attributes & CouchDB Rich Queries:** `role=labtech` eCert enforcement via Fabric CA, packaged CouchDB index (`META-INF/statedb/couchdb/collections/labPrivate/indexes/indexTestType.json`), and `ResultsByType` rich query.

### MedChain Takeaway
Demonstrates the exact privacy and consent primitives MedChain needs: salted off-chain document commitments, transient data, time-bound/revocable data sharing, ABAC via Fabric CA, and Gateway SDK event listeners.

---

## 3. Toy 2: CertChain (`toy2/`)

### Scenario
A university (`UniversityMSP`) issues and revokes degree certificates on `certchannel`, while an employer (`EmployerMSP`) verifies candidate PDFs (`VALID`, `REVOKED`, `MISMATCH`, `NOT_FOUND`). Built **from scratch** without `fabric-samples/test-network`.

### Key Progression & Features Implemented
- **Hand-Written Network Config:** `crypto-config.yaml` (with `EnableNodeOUs: true` and `SANS` for `localhost`), `configtx.yaml` (defining `OrdererOrg`, `UniversityMSP`, `EmployerMSP`, `AnchorPeers`, `BatchTimeout`, `BatchSize`, and `CertChannel` Raft profile), `compose.yaml` (Docker network, persistent volumes, TLS, and Docker socket for chaincode containers), `peercfg/core.yaml`, and `env.sh`.
- **Channel Participation (`osnadmin`):** Joining the orderer to `certchannel` via the admin TLS endpoint (`7053`) without a system channel.
- **Endorsement vs. Contract Rejection:** Tested `OR('UniversityMSP.peer')` endorsement policy — verifying that contract-level rejections (`ERR_ROLE`, `ERR_EXISTS`, `ERR_HASH`) fail during simulation, whereas endorsing only via `EmployerMSP` reaches the orderer and is invalidated on commit with `ENDORSEMENT_POLICY_FAILURE`.

### MedChain Takeaway
Removed the `test-network` black box: clarified how MSP directories, TLS certificates, `osnadmin`, Docker networking, and endorsement policies work under the hood.

---

## 4. Toy 3: PharmaTrace (`toy3/`)

### Scenario
A 4-organization pharmaceutical supply chain (**Manufacturer**, **Distributor**, **Pharmacy**, **Regulator**) sharing `pharmachannel` to track medicine batches from factory to patient and enable instant regulator recalls.

### Key Progression & Features Implemented
- **Decentralized SmartBFT Ordering:** No separate orderer org — each of the 4 organizations runs its own BFT orderer node, surviving 1 stopped/faulty orderer while halting if 2 fail.
- **Production Identity Management (Fabric CA):** Replaced `cryptogen` with per-org Fabric CAs, enrolling `mfg-officer` (`role=producer`), `dist-officer` (`role=distributor`), `pharmacist` (`role=dispenser`), and `inspector` (`role=inspector`).
- **Confidential Pricing & Audit Trail:** Manufacturer-to-Distributor confidential price via transient data and private collection, `GetBatchHistory` ledger provenance, `QueryByDrug` CouchDB rich query, and `OutOf(2, ...)` endorsement policy.
- **Full Automation & Acceptance Suite:** Reproducible `down.sh`, `up.sh`, and `test.sh` covering 13 end-to-end acceptance tests (T1–T13), including fault tolerance, `/healthz`, and Prometheus `/metrics`.

### MedChain Takeaway
Provides the blueprint for MedChain's production topology: multi-org BFT consensus, Fabric CA role attributes, CouchDB rich queries, private collections, and automated end-to-end verification.
