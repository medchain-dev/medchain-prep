# Toy 3: PharmaTrace

A 4-organization Hyperledger Fabric v3.1.5 pharmaceutical supply chain network on `pharmachannel` using **SmartBFT** ordering, **Fabric CA** (no `cryptogen`), **CouchDB** rich queries, and **Private Data Collections**, fully automated via `up.sh`, `down.sh`, and `test.sh`.

---

## 1. Network Diagram

```text
                           Channel: pharmachannel (SmartBFT, V3_0)
  +-----------------------------------------------------------------------------------+
  |                                                                                   |
  |  [ManufacturerMSP]           [DistributorMSP]            [PharmacyMSP]   [RegulatorMSP]
  |  CA: 7054                    CA: 8054                    CA: 9054        CA: 10054
  |  - orderer (7050, 7053)      - orderer (8050, 8053)      - orderer       - orderer
  |  - peer0 + couchdb (7051)    - peer0 + couchdb (8051)      (9050, 9053)    (10050, 10053)
  |  - peer1 + couchdb (7061)    - user: dist-officer        - peer0 (9051)  - peer0 (10051)
  |  - user: mfg-officer           (role=distributor)        - user:         - user:
  |    (role=producer)                                         pharmacist      inspector
  |                                                            (role=dispenser)(role=inspector)
  +-----------------------------------------------------------------------------------+
         |                              |
         +---- Private Collection ------+
               "priceCollection" (ManufacturerMSP + DistributorMSP only)
```

- **Total containers when running:** 4 Fabric CAs (`docker-compose-ca.yaml`) + 4 BFT orderers + 5 peers + 5 CouchDB instances (`docker-compose-nodes.yaml`).
- **Operations endpoints:** Every peer and orderer exposes `/healthz` and Prometheus `/metrics`.

---

## 2. Policy Rationale

| Policy / Config | Value Set | Why |
| :--- | :--- | :--- |
| **Org `Admins` / `Endorsement`** | `OR('<Org>MSP.admin')` / `OR('<Org>MSP.peer')` | Uses `NodeOUs` (`Enable: true` in `config.yaml`) so any identity enrolled with `admin` or `peer` OU is authorized without separate `admincerts` folders. |
| **Org `Writers`** | `OR('<Org>MSP.admin', '<Org>MSP.client', '<Org>MSP.orderer')` | Peers do not submit transactions on their own; clients, admins, and orderer consensus messages need write permissions. |
| **Application `LifecycleEndorsement` & `Admins`** | `ImplicitMeta: MAJORITY Endorsement` / `MAJORITY Admins` | Prevents any single organization (out of 4) from unilaterally modifying channel config or committing new chaincode definitions. |
| **Orderer `OrdererType` & `ConsenterMapping`** | `BFT` (4 consenters, 1 per org) | No single org is trusted to run ordering alone; tolerates $f = 1$ stopped or Byzantine orderer while halting if 2 fail. |
| **Chaincode Endorsement Policy** | `OutOf(2, 'ManufacturerMSP.peer', 'DistributorMSP.peer', 'PharmacyMSP.peer')` | Any two supply-chain organizations must endorse public ledger transitions (`CreateBatch`, `TransferBatch`, `AcceptBatch`, `Dispense`); the Regulator inspects/recalls without blocking normal supply flow. |
| **`priceCollection` PDC Policy** | `OR('ManufacturerMSP.member', 'DistributorMSP.member')`, `memberOnlyRead: true`, `memberOnlyWrite: true`, collection-level endorsement `OR('ManufacturerMSP.peer', 'DistributorMSP.peer')` | Keeps wholesale price off the public channel ledger and unreadable by Pharmacy or Regulator, while allowing Manufacturer/Distributor price updates without Pharmacy endorsement. |

---

## 3. Running & Testing

```bash
# 1. Chaincode unit tests
cd chaincode/pharmatrace && go test -v ./...

# 2. Full clean setup + 13 acceptance tests (T1–T13)
cd ../..
./network/scripts/down.sh && ./network/scripts/up.sh && ./network/scripts/test.sh

# 3. Teardown
./network/scripts/down.sh
```

---

## 4. Help Used
- **Official References:** Hyperledger Fabric v3.1 SmartBFT sample `configtx.yaml`, Fabric CA user guide (`--enrollment.profile tls`, `--id.attrs`, `NodeOUs`), and Private Data Collection documentation.
- **Course Materials:** Toy 2 (*CertChain*) reference files and Toy 3 (*PharmaTrace*) specification handout.
- **AI Assistance:** AI coding assistance (Antigravity / Gemini) was used for reviewing network/chaincode configuration issues, organizing repository structure, and drafting/formatting this documentation after running and verifying the automated test suite.
