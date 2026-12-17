# EIP-7702 delegation census (Ethereum mainnet)

How many mainnet accounts hold a live EIP-7702 delegation, how much ETH they hold, and how much of the count is address poisoning or other bulk-created empty accounts.

Why: in the post-quantum key rotation discussion (https://ethresear.ch/t/26356), an account that holds a 7702 delegation has to clear it before it can take a key under the "set-key" proposal. The thread has no count of how many accounts that affects.

## Result

State block: **26,651,000** (2026-12-17 UTC, finalized when read). Authorization tuples from every block from 22,431,084 (7702 activation) to 26,650,999: 4,220 chunks of 1,000 blocks, none missing. Blocks came from two keyless public endpoints, state from a keyed endpoint.

| | |
|---|---:|
| Authorization tuples (847 with no recoverable signer, left out below) | 32,234,674 |
| Distinct signers | 14,502,281 |
| Signers with a live delegation at the state block | 14,400,615 |
| ... whose delegate is the one in their latest tuple | 14,396,003 (99.97%) |
| Signers with no code (cleared, or tuple never applied) | 101,666 |
| Distinct live delegates | 7,040 |
| ETH held by delegated accounts | 286,176 |

Balance of the 14.40M delegated accounts:

| ETH balance | Accounts | Share |
|---|---:|---:|
| exactly 0 | 12,323,312 | 85.6% |
| at least 0.001 | 488,652 | 3.4% |
| at least 0.01 | 184,604 | 1.3% |
| at least 1 | 17,668 | 0.12% |
| at least 100 | 326 | |

By class of delegate (mechanical rules, not labels; `results/classes-at-26651000.csv`):

| Class | Delegates | Accounts | Share | ETH | Accounts with 0.001 ETH or more |
|---|---:|---:|---:|---:|---:|
| On the poisoning list of Magicians thread 30651 (five delegates; that thread's claim, not verified here) | 5 | 1,210,297 | 8.4% | 2 | 9 |
| Other delegates whose Sourcify-verified contract name is "Poisoner" | 3 | 707,037 | 4.9% | 1 | 2 |
| Bulk and empty: 1,000 or more accounts, 99% or more with zero balance | 79 | 2,989,669 | 20.8% | 0.3 | 18 |
| Everything else | 6,953 | 9,493,612 | 65.9% | 286,172 | 488,623 |

Concentration (`results/concentration-at-26651000.csv`):

| | Accounts | ETH |
|---|---:|---:|
| 10 largest delegates by accounts | 65% of accounts | 50% of ETH |
| 10 largest delegates by ETH | 12% of accounts | 84% of ETH |
| 20 largest delegates by ETH | 15% of accounts | 97% of ETH |

Readings:

- About 14.4 million accounts hold a live delegation. 86% of them hold no ETH, and at least 34% sit under delegates that are poisoning or bulk-created and empty by the rules above. Those three classes hold under 4 ETH together.
- If "has at least 0.001 ETH" is the test, about 489,000 accounts would have to clear a delegation before a set-key migration. They hold essentially all of the 286,000 ETH, and 20 delegate contracts cover 97% of it.
- "Everything else" is not "real wallets". The largest delegate in it has 3.17 million accounts, 95% with zero balance and 0.4 ETH in total; it misses the 99% rule narrowly. The bulk share is a floor.

## What was not measured

- Token and NFT holdings. An account with no ETH can still hold tokens, so 489,000 is a floor for accounts with something in them.
- Activity (last transaction) and funding sources.
- Other chains.
- Who operates each delegate. The per-delegate table is produced by the tool (`results/census-at-<block>.csv`) but is not included here, because the delegates are not labelled from primary sources yet.
- One state read. The check on it is the spot-check below, not a second full read.

## Method

1. `scan/census scan`: read every block, take each type-4 transaction's `authorizationList`, recover the signer of each tuple (go-ethereum v1.17.11). One CSV per 1,000 blocks in `data/auths/`. Resumable.
2. `scan/state_bulk.py`: read code and balance of every distinct signer at one fixed block. It reads 10,000 accounts per `eth_call` by running a 50-byte loop (`scan/statecall.py`: `EXTCODECOPY`, `EXTCODESIZE`, `BALANCE` per address) as overridden code at an unused address. Read-only, nothing is deployed. 14.5 million accounts take about 1,450 calls. A live delegation is 23 bytes of code, `0xef0100 || delegate`.
3. `scan/report2.py`: per-delegate counts and the tables above.

Checks:

- The bulk reader against plain `eth_getCode` and `eth_getBalance` at block 26,631,000: 5,000 of 5,000 accounts identical.
- `scan/spotcheck.py` at the state block: 30 random accounts for each of the 20 largest delegates plus 30 with no code, re-read with plain calls: 630 of 630 identical.
- 99.3% of recovered signers hold a delegation and 99.97% of those point at the delegate in their latest tuple. A wrong signer recovery would give addresses with no code.
- A first run on 93% of the blocks gave the same shares (86% zero balance, 3.3% with 0.001 ETH or more).

## Reproduce

```bash
cd scan && go build -o census . && cd ..
ETH_RPC_URLS=https://ethereum-rpc.publicnode.com,https://rpc.mevblocker.io \
  ./scan/census scan -from 22431084 -to 26650999 -workers 3 -batch 10 -passes 5 -data data   # about 50 hours
ETH_RPC_URL=... bash scan/finish.sh 26651000                                             # state read and report, about 20 minutes
ETH_RPC_URL=... python3 scan/spotcheck.py data 26651000
```

The state endpoint has to serve state at the chosen block and accept the state-override argument of `eth_call`.

## Licence

MIT.
