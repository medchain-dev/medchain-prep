# MedChain Prep — Hyperledger Fabric Engineering & Toy Projects

This repository consolidates three progressive Hyperledger Fabric engineering exercises (**Toy 1: LabLedger**, **Toy 2: CertChain**, **Toy 3: PharmaTrace**) completed prior to building **MedChain**. All three projects have been tested end-to-end and documented here as a reproducible reference for setup, architecture, and evaluation.

```text
medchain-prep/
├── README.md       # Prerequisites, Fabric learnings, Toy 1–3 run guides & MedChain mapping
├── .gitignore      # Excludes vendor/, compiled binaries, crypto material & generated artifacts
├── toy1/           # LabLedger: Go chaincode, mocked unit tests, PDC, CA role & Gateway CLI
├── toy2/           # CertChain: Guided 2-org Fabric network (cryptogen + Raft + peer CLI)
└── toy3/           # PharmaTrace: 4-org SmartBFT network, Fabric CA, CouchDB & automated suite
```

---

## 1. Prerequisites

All three projects were built and verified on the following toolchain (Linux / WSL2):

- **Hyperledger Fabric binaries & Docker images:** `v3.1.5` (`peer`, `orderer`, `osnadmin`, `cryptogen`, `configtxgen`, `fabric-ccenv`)
- **Fabric CA client & server:** `v1.5.17` (`fabric-ca-client`)
- **Docker Engine & Compose plugin:** Docker `v29+` / Compose v2+
- **Go:** `1.25+` for Toy 1 (`go.mod` specifies `1.25.0`), `1.22+` for Toy 2/3 (all tested on Go `1.27.4`)
- **Utilities:** `jq`, `openssl`, `curl`, `sha256sum`
- **`fabric-samples` location:** Expected at `~/medchain/fabric-samples`
  - `toy1/client/main.go` and Toy 3's `up.sh`/`test.sh` read Fabric binaries/config or `test-network` crypto paths from `$HOME/medchain/fabric-samples`; `toy1/env.sh` sets `TN=$PWD` and expects to be sourced from inside `test-network`.
  - Toy 2's `toy2/env.sh` defaults to `FABRIC_SAMPLES=${FABRIC_SAMPLES:-$HOME/medchain/fabric-samples}` (override with `export FABRIC_SAMPLES=/path/to/fabric-samples` if installed elsewhere).

> **Why `go mod vendor` is run before packaging even though `vendor/` is in `.gitignore`:**
> `peer lifecycle chaincode package` compiles Go chaincode inside an isolated `fabric-ccenv` Docker container without internet access, so all Go dependencies must be bundled inside the `.tar.gz` package via `vendor/`. Keeping `**/vendor/` in `.gitignore` avoids committing ~900+ third-party files while allowing `go mod vendor` to regenerate them cleanly on demand.

---

## 2. What I Learned in Hyperledger Fabric

### 2.1 Execute–Order–Validate & Determinism
Fabric separates transaction **execution** (endorsement simulation on peers), **ordering** (block creation by orderers), and **validation** (signature + MVCC read-set checks before committing to state). Because multiple peers simulate proposals independently and compare read/write sets, chaincode must be deterministic — always use `ctx.GetStub().GetTxTimestamp()` instead of `time.Now()`.

### 2.2 `register` vs `enroll`, and MSP vs TLS Enrollment
In Toy 3 (with `cryptogen` disallowed), every identity goes through two steps on its org's Fabric CA:
1. **`fabric-ca-client register`** (done by `ca-admin`) declares an account, secret, type (`peer`, `orderer`, `admin`, `client`), and optional eCert attributes (e.g., `role=producer:ecert` in Toy 3 or `role=labtech:ecert` in Toy 1).
2. **`fabric-ca-client enroll`** exchanges that secret for a signed X.509 certificate and private key.
   - A **default enroll** issues the node/user's **MSP identity** (`msp/signcerts/cert.pem`) used to sign transactions and blocks.
   - A **second enroll with `--enrollment.profile tls`** issues the **TLS keypair** (`signcerts/cert.pem`, `keystore/*_sk`, `tlscacerts/*.pem` — copied by `up.sh` to `tls/server.crt`, `tls/server.key`, `tls/ca.crt`) used strictly for encrypted gRPC transport between peers, orderers, and CLI clients.

### 2.3 CN vs SAN (`--csr.hosts` and `SANS`)
Modern gRPC/TLS verifies the server hostname against the certificate's **Subject Alternative Names (SANs)**, not the Common Name (CN). When containers talk to `peer0.manufacturer.example.com` over the Docker network while host CLI scripts connect to `localhost:7051`, both names must be embedded in the TLS cert — via `SANS: [localhost, 127.0.0.1]` in Toy 2 (`crypto-config.yaml`) and `--csr.hosts "$host" --csr.hosts localhost` in Toy 3 (`up.sh`).

### 2.4 `NodeOUs` (`config.yaml` with `Enable: true`)
Copying `msp/config.yaml` with `NodeOUs: Enable: true` and mapping `ClientOUIdentifier`, `PeerOUIdentifier`, `AdminOUIdentifier`, and `OrdererOUIdentifier` to the org CA certificate allows Fabric to classify identities directly from their X.509 `OU` field. Without `NodeOUs` enabled (or if the `Certificate:` path in `config.yaml` does not match `cacerts/`), policies like `OR('ManufacturerMSP.admin')` or `OR('Org1MSP.peer')` fail even with a valid cert.

### 2.5 `ConsenterMapping` & Orderer TLS Certs in BFT
In Toy 3 (`OrdererType: BFT` with `ChannelCapabilities: V3_0: true`), `configtx.yaml` maps each consenter (`ID: 1..4`) with its `Host`, `Port`, `MSPID`, MSP `Identity`, `ClientTLSCert`, and `ServerTLSCert`. Using the TLS certificate generated via `--enrollment.profile tls` for both `ClientTLSCert` and `ServerTLSCert` works for mutual-TLS orderer-to-orderer traffic as long as the cert's key usage and SANs match the consenter `Host`.

### 2.6 SmartBFT Quorum ($3f + 1$) & Fault Tolerance
With 4 orderers ($N = 3f + 1 \Rightarrow f = 1$), SmartBFT requires a quorum of $2f + 1 = 3$ orderers to make progress:
- Stopping **1 orderer** still lets transactions commit and triggers a **view change** if the current leader goes down.
- Stopping **2 orderers** drops active nodes below 3, so consensus halts cleanly without committing inconsistent blocks; restarting them allows peers/orderers to catch up to the same block height.

### 2.7 Fabric CA Initialization Trap (`CSR_CN` & First-Start State)
A Fabric CA server generates its root CA certificate, `tls-cert.pem`, and SQLite identity database **only on its very first boot** when its home directory is empty. Updating environment variables (such as `CSR_CN` or host settings) in `docker-compose-ca.yaml` has no effect on subsequent restarts unless the CA volume and `generated/fabric-ca/` files (which may be root-owned inside the container, cleaned via `busybox` in `down.sh`) are completely removed first.

### 2.8 Endorsement Policy Rejection vs. Contract-Level Rejection
- **Contract-level checks** (`GetMSPID()`, `AssertAttributeValue()`, input validation) reject during **peer simulation** — the proposal never reaches the orderer and no ledger block is written.
- **Endorsement policy checks** (e.g., signing a Toy 2 transaction only with `EmployerMSP` when policy is `OR('UniversityMSP.peer')`, or signing a Toy 3 `CreateBatch` with only 1 org when policy is `OutOf(2, ...)`) pass simulation, get ordered into a block, and are **invalidated at commit time** with `ENDORSEMENT_POLICY_FAILURE`.

---

## 3. Toy 1: LabLedger (`toy1/`)

### Scenario
A diagnostic lab (`Org1MSP`) records cryptographic proof of lab test reports on `mychannel` using `fabric-samples/test-network`, while an insurer (`Org2MSP`) verifies report integrity and accesses private test details only inside a lab-granted, time-bound consent window.

### Implemented Features
- **Chaincode (`toy1/labresult/chaincode/smartcontract.go`):**
  - `CreateResult` (`Org1MSP` + CA attribute `role=labtech`), reads `testType` and `patientReference` from transient `privateDetails`, stores public hash/metadata on-chain, stores sensitive fields in `labPrivate`, and emits `ResultCreated`.
  - `GrantAccess` / `RevokeAccess` / `ReadDetails`: time-bound sharing via `_implicit_org_Org2MSP` with SHA-256 hash integrity verification against `GetPrivateDataHash`.
  - `ResultsByType`: CouchDB rich query over `labPrivate` backed by `META-INF/statedb/couchdb/collections/labPrivate/indexes/indexTestType.json`.
  - `VerifyResult`, `ReadResult`, `ResultExists`, `GetAllResults`.
- **Unit Tests (`toy1/labresult/chaincode/smartcontract_test.go`):** 17 tests using mocked `TransactionContext` and `ChaincodeStub`.
- **Gateway Client (`toy1/client/main.go`):** Go CLI (`lab add`, `lab query`, `lab grant`, `lab revoke`, `insurer verify`, `insurer read`, `listen`) using salted SHA-256 commitments (`SHA256(file || salt)`).

### How to Run & Test (`toy1/`)
1. **Run Unit Tests & Build Client:**
   ```bash
   cd toy1/labresult && go test -v ./...
   cd ../client && go vet ./... && go build -o /tmp/toy1-client .
   ```
2. **Start Test Network (CA + CouchDB) & Deploy Chaincode:**
   ```bash
   cd ~/medchain/fabric-samples/test-network
   ./network.sh down
   ./network.sh up createChannel -c mychannel -ca -s couchdb

   (cd ~/medchain-prep/toy1/labresult && go mod vendor)
   source ~/medchain-prep/toy1/env.sh && as_lab

   ./network.sh deployCC -c mychannel -ccn labresult \
     -ccp ~/medchain-prep/toy1/labresult -ccl go \
     -ccv 1.4 -ccs 1 -ccep "OR('Org1MSP.peer','Org2MSP.peer')" \
     -cccg ~/medchain-prep/toy1/labresult/chaincode/collections_config.json
   ```
3. **Register & Enroll `labtech1` (`role=labtech:ecert`):**
   ```bash
   export FABRIC_CA_CLIENT_HOME=$TN/organizations/peerOrganizations/org1.example.com/
   export CA_TLS=$TN/organizations/fabric-ca/org1/ca-cert.pem

   fabric-ca-client register --caname ca-org1 --id.name labtech1 --id.secret labtech1pw \
     --id.type client --id.attrs 'role=labtech:ecert' --tls.certfiles "$CA_TLS"
   fabric-ca-client enroll -u https://labtech1:labtech1pw@localhost:7054 --caname ca-org1 \
     -M "$TN/organizations/peerOrganizations/org1.example.com/users/labtech1@org1.example.com/msp" \
     --tls.certfiles "$CA_TLS"
   cp "$TN/organizations/peerOrganizations/org1.example.com/msp/config.yaml" \
     "$TN/organizations/peerOrganizations/org1.example.com/users/labtech1@org1.example.com/msp/"
   ```
4. **Run Gateway Client Flows:**
   ```bash
   # Terminal 1: event listener (or run /tmp/toy1-client built in step 1)
   cd ~/medchain-prep/toy1/client && go run . listen

   # Terminal 2: add, query, verify, grant, read, revoke
   cd ~/medchain-prep/toy1/client
   printf 'Fake CBC Report\n' > /tmp/report.pdf
   go run . lab add /tmp/report.pdf CBC P-001   # note printed Result ID (starts at R-0002) & Salt
   go run . lab query CBC
   go run . insurer verify R-0002 /tmp/report.pdf "<SALT>"
   EXPIRY=$(( $(date +%s) + 60 ))
   go run . lab grant R-0002 $EXPIRY CBC P-001
   go run . insurer read R-0002
   go run . lab revoke R-0002
   ```
5. **Teardown:**
   ```bash
   cd ~/medchain/fabric-samples/test-network && ./network.sh down
   ```

---

## 4. Toy 2: CertChain (`toy2/`)

### Scenario
A **guided custom 2-organization network** (`cryptogen`-based, built without `test-network`): a University (`UniversityMSP`) issues and revokes degree certificates on `certchannel`, while an Employer (`EmployerMSP`) verifies candidate PDFs (`VALID`, `REVOKED`, `MISMATCH`, `NOT_FOUND`).

### Implemented Components
- **Network Configs:** `crypto-config.yaml` (`Orderer`, `University`, `Employer`, `EnableNodeOUs: true`, `SANS`), `configtx.yaml` (single-node `etcdraft` orderer, `AnchorPeers`, `CertChannel` profile), `compose.yaml` (3 containers on `certchain_net` with TLS, health endpoints, named ledger volumes, and Docker socket mount), `peercfg/core.yaml`, and `env.sh` (`as_university`, `as_employer`, `cc_invoke`, `cc_query`).
- **Chaincode (`toy2/chaincode/certificate/certificate.go`):** `IssueCertificate`, `RevokeCertificate`, `ReadCertificate`, `VerifyCertificate`, `GetAllCertificates` with `OR('UniversityMSP.peer')` endorsement policy.

### How to Run & Test (`toy2/`)
1. **Free Ports & Generate Crypto/Channel Artifacts:**
   ```bash
   cd ~/medchain/fabric-samples/test-network && ./network.sh down

   cd ~/medchain-prep/toy2
   source env.sh
   mkdir -p channel-artifacts
   cryptogen generate --config=crypto-config.yaml --output=organizations
   configtxgen -configPath . -profile CertChannel \
     -outputBlock channel-artifacts/certchannel.block -channelID certchannel
   docker compose up -d && sleep 3
   ```
2. **Join Orderer (`osnadmin`) & Peers to `certchannel`:**
   ```bash
   osnadmin channel join --channelID certchannel --config-block channel-artifacts/certchannel.block \
     -o localhost:7053 --ca-file "$ORDERER_CA" --client-cert "$ORDERER_ADMIN_CERT" --client-key "$ORDERER_ADMIN_KEY"

   as_university && peer channel join -b channel-artifacts/certchannel.block
   as_employer   && peer channel join -b channel-artifacts/certchannel.block
   ```
3. **Package, Install, Approve & Commit Chaincode:**
   ```bash
   (cd chaincode/certificate && go mod vendor)
   peer lifecycle chaincode package certificate.tar.gz \
     --path chaincode/certificate --lang golang --label certificate_1.0

   as_university && peer lifecycle chaincode install certificate.tar.gz
   as_employer   && peer lifecycle chaincode install certificate.tar.gz

   export PKG_ID=$(peer lifecycle chaincode calculatepackageid certificate.tar.gz)
   export POLICY="OR('UniversityMSP.peer')"

   for who in as_university as_employer; do
     $who
     peer lifecycle chaincode approveformyorg -o localhost:7050 --tls --cafile "$ORDERER_CA" \
       --channelID certchannel --name certificate --version 1.0 --sequence 1 \
       --package-id "$PKG_ID" --signature-policy "$POLICY" --waitForEvent
   done

   peer lifecycle chaincode commit -o localhost:7050 --tls --cafile "$ORDERER_CA" \
     --channelID certchannel --name certificate --version 1.0 --sequence 1 \
     --signature-policy "$POLICY" \
     --peerAddresses localhost:7051 --tlsRootCertFiles "$UNI_TLS" \
     --peerAddresses localhost:9051 --tlsRootCertFiles "$EMP_TLS"
   ```
4. **Verify via `peer` CLI (`cc_invoke` / `cc_query`):**
   ```bash
   printf 'fake degree certificate' > /tmp/degree.pdf
   HASH=$(cat /tmp/degree.pdf <(printf '%s' "s3cr3t-salt") | sha256sum | cut -d' ' -f1)

   as_university User1
   cc_invoke "{\"function\":\"IssueCertificate\",\"Args\":[\"IITI-2026-0001\",\"ref-7f3a\",\"B.Tech CSE\",\"2026\",\"$HASH\"]}"
   as_employer
   cc_query "{\"Args\":[\"VerifyCertificate\",\"IITI-2026-0001\",\"$HASH\"]}"   # -> VALID
   as_university User1
   cc_invoke '{"function":"RevokeCertificate","Args":["IITI-2026-0001","issued in error"]}'
   as_employer
   cc_query "{\"Args\":[\"VerifyCertificate\",\"IITI-2026-0001\",\"$HASH\"]}"   # -> REVOKED
   ```
5. **Teardown:**
   ```bash
   docker compose down -v
   docker rm -f $(docker ps -aq --filter name=dev-peer) 2>/dev/null || true
   rm -rf organizations channel-artifacts certificate.tar.gz
   ```

---

## 5. Toy 3: PharmaTrace (`toy3/`)

### Scenario
A 4-organization pharmaceutical supply chain (**Manufacturer**, **Distributor**, **Pharmacy**, **Regulator**) sharing `pharmachannel` with decentralized **SmartBFT** ordering (each org runs one orderer node), **Fabric CA** identities with role attributes, **CouchDB** rich queries, and confidential pricing. See [toy3/README.md](toy3/README.md) for the network diagram and per-policy rationale.

### Implemented Components
- **Network (`toy3/network/`):** `docker-compose-ca.yaml` (4 CAs), `docker-compose-nodes.yaml` (14 Fabric/CouchDB nodes: 4 SmartBFT orderers + 5 peers + 5 CouchDB containers), `configtx.yaml` (`BFT`, `V3_0`, `ConsenterMapping`, `AnchorPeers`, `OrdererEndpoints`), and automated scripts `network/scripts/{up.sh,down.sh,test.sh}`.
- **Chaincode (`toy3/chaincode/pharmatrace/`):** `CreateBatch`, `TransferBatch`, `AcceptBatch`, `Dispense`, `RecallBatch`, `SetPrice`/`ReadPrice` (transient data + `priceCollection`), `GetBatchHistory`, `QueryByDrug` (backed by `META-INF/statedb/couchdb/indexes/indexDrug.json`), plus unit tests (`pharmatrace_test.go`).

### How to Run & Test (`toy3/`)
1. **Run Chaincode Unit Tests:**
   ```bash
   cd ~/medchain-prep/toy3/chaincode/pharmatrace && go test -v ./...
   ```
2. **Run Full Automated Network & 13 Acceptance Tests (T1–T13):**
   ```bash
   cd ~/medchain-prep/toy3
   ./network/scripts/down.sh && ./network/scripts/up.sh && ./network/scripts/test.sh
   ```
3. **Teardown:**
   ```bash
   ./network/scripts/down.sh
   ```

---

## 6. How These Build Up to MedChain

| Capability | Toy 1 (`LabLedger`) | Toy 2 (`CertChain`) | Toy 3 (`PharmaTrace`) | MedChain Application |
| :--- | :--- | :--- | :--- | :--- |
| **Network Setup** | `test-network` | Guided 2-org + Raft (`cryptogen`) | Custom 4-org + SmartBFT | Multi-org healthcare & insurance consortium |
| **Identity & Access** | Org MSP + CA `role=labtech` | `cryptogen` + `NodeOUs` | Per-org Fabric CA + role eCerts | Role-based access across patients, hospitals, labs & insurers |
| **Privacy** | `labPrivate` PDC + `_implicit_org` + transient | Salted PDF hashes only | `priceCollection` PDC + transient | Encrypted off-chain ABDM Health Lockers + on-chain hashes & consent |
| **Endorsement** | `OR(Org1, Org2)` | `OR(University)` | `OutOf(2, Mfg, Dist, Pharm)` | Multi-party endorsement for clinical validity & insurance claims |
| **State DB** | CouchDB + `indexTestType` | LevelDB | CouchDB + `indexDrug` | Rich queries for the On-Chain Test Validity Registry & audit logs |
| **Client** | Go Gateway SDK + events | `peer` CLI (`env.sh` helpers) | Automated bash suite (`peer` / `osnadmin`) | Gateway backend services & event-driven workflows |

---

## 7. Help Used
- **Official References:** Hyperledger Fabric v3.1 documentation (`test-network`, Fabric CA, Private Data Collections, SmartBFT ordering, Fabric Gateway Go SDK) and `fabric-samples` configuration templates.
- **Course / Lab Guides:** Project specification handouts for Week 1 setup, Toy 1 (*LabLedger*), Toy 2 (*CertChain*), and Toy 3 (*PharmaTrace*).
- **AI Assistance:** AI coding assistance (Antigravity / Gemini) was used to audit Toy 1–3 against the specification, fix a struct typo and add mocked unit tests in Toy 1, and structure/refine this documentation after all tests were run and verified.
