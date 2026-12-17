// census: counts live EIP-7702 delegations on Ethereum mainnet.
//
//	census scan   -from N -to M   read blocks, write one CSV row per authorization tuple
//	census state  -block B        read code, balance and nonce of every authority at block B
//	census report -block B        aggregate per delegate into results/
//
// The RPC endpoint comes from the ETH_RPC_URL environment variable. Nothing is
// written to the chain; every call is a read.
//
// The authority of each tuple is recovered with go-ethereum's own
// SetCodeAuthorization.Authority(), so it is the address a geth node would
// derive. A tuple in a transaction is only a request: it is skipped by the
// protocol if the nonce or chain id does not match. That is why `state`
// confirms every account against eth_getCode at one fixed block.
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

const chunk = 1000 // blocks per output file

var (
	rpcURL = os.Getenv("ETH_RPC_URL")
	client = &http.Client{Timeout: 90 * time.Second}
)

type rpcReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  []any  `json:"params"`
}

type rpcResp struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
	// Some providers answer a throttled batch with bare {"code","message"} objects.
	Code    json.RawMessage `json:"code"`
	Message string          `json:"message"`
}

// batch sends one JSON-RPC batch and returns the results indexed by request position.
func batch(url string, reqs []rpcReq) ([]json.RawMessage, error) {
	for i := range reqs {
		reqs[i].JSONRPC, reqs[i].ID = "2.0", i
	}
	body, _ := json.Marshal(reqs)
	hr, _ := http.NewRequest("POST", url, bytes.NewReader(body))
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept-Encoding", "gzip")
	resp, err := client.Do(hr)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var rd io.Reader = resp.Body
	if resp.Header.Get("Content-Encoding") == "gzip" {
		if rd, err = gzip.NewReader(resp.Body); err != nil {
			return nil, err
		}
	}
	raw, err := io.ReadAll(rd)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("http %d: %.200s", resp.StatusCode, raw)
	}
	var rs []rpcResp
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil, fmt.Errorf("bad batch response: %.200s", raw)
	}
	out := make([]json.RawMessage, len(reqs))
	for _, r := range rs {
		if len(r.Result) == 0 && r.Message != "" {
			return nil, fmt.Errorf("rpc error: %s", r.Message)
		}
		if r.ID < 0 || r.ID >= len(reqs) {
			continue
		}
		if len(r.Error) > 0 && string(r.Error) != "null" {
			return nil, fmt.Errorf("rpc error: %.200s", r.Error)
		}
		out[r.ID] = r.Result
	}
	for i, r := range out {
		if len(r) == 0 || string(r) == "null" {
			return nil, fmt.Errorf("no result for request %d (%s %v)", i, reqs[i].Method, reqs[i].Params)
		}
	}
	return out, nil
}

// retry runs a batch up to 8 times with growing pauses (about two minutes in all).
func retry(url string, reqs []rpcReq) ([]json.RawMessage, error) {
	var err error
	for a := 0; a < 8; a++ {
		var out []json.RawMessage
		if out, err = batch(url, reqs); err == nil {
			return out, nil
		}
		time.Sleep(time.Duration(1<<a) * 500 * time.Millisecond)
	}
	return nil, err
}

// endpoints returns the block-reading endpoints: ETH_RPC_URLS (comma-separated)
// if set, otherwise ETH_RPC_URL.
func endpoints() []string {
	var out []string
	for _, u := range strings.Split(os.Getenv("ETH_RPC_URLS"), ",") {
		if u = strings.TrimSpace(u); u != "" {
			out = append(out, u)
		}
	}
	if len(out) == 0 && rpcURL != "" {
		out = []string{rpcURL}
	}
	return out
}

type block struct {
	Number       hexutil.Uint64 `json:"number"`
	Timestamp    hexutil.Uint64 `json:"timestamp"`
	Transactions []struct {
		Hash  common.Hash                  `json:"hash"`
		From  common.Address               `json:"from"`
		Type  hexutil.Uint64               `json:"type"`
		Auths []types.SetCodeAuthorization `json:"authorizationList"`
	} `json:"transactions"`
}

var authHeader = []string{"block", "timestamp", "tx_hash", "tx_from", "auth_index", "chain_id", "delegate", "auth_nonce", "authority"}

// scanChunk reads blocks [start, end] and writes dir/<start>.csv atomically.
// It returns the number of tuples written.
func scanChunk(url, dir string, start, end uint64, per int) (int, error) {
	var rows [][]string
	for b := start; b <= end; b += uint64(per) {
		var reqs []rpcReq
		for n := b; n <= end && n < b+uint64(per); n++ {
			reqs = append(reqs, rpcReq{Method: "eth_getBlockByNumber", Params: []any{hexutil.EncodeUint64(n), true}})
		}
		res, err := retry(url, reqs)
		if err != nil {
			return 0, err
		}
		for i, raw := range res {
			var bl block
			if err := json.Unmarshal(raw, &bl); err != nil {
				return 0, fmt.Errorf("block %d: %w", b+uint64(i), err)
			}
			if uint64(bl.Number) != b+uint64(i) {
				return 0, fmt.Errorf("asked for block %d, got %d", b+uint64(i), bl.Number)
			}
			for _, tx := range bl.Transactions {
				if tx.Type != 4 {
					continue
				}
				for j := range tx.Auths {
					a := &tx.Auths[j]
					authority := "" // empty: the signature does not recover to an address
					if addr, err := a.Authority(); err == nil {
						authority = strings.ToLower(addr.Hex())
					}
					rows = append(rows, []string{
						strconv.FormatUint(uint64(bl.Number), 10), strconv.FormatUint(uint64(bl.Timestamp), 10),
						tx.Hash.Hex(), strings.ToLower(tx.From.Hex()), strconv.Itoa(j),
						a.ChainID.Dec(), strings.ToLower(a.Address.Hex()), strconv.FormatUint(a.Nonce, 10), authority,
					})
				}
			}
		}
	}
	tmp := filepath.Join(dir, fmt.Sprintf("%d.csv.tmp", start))
	f, err := os.Create(tmp)
	if err != nil {
		return 0, err
	}
	w := csv.NewWriter(f)
	w.Write(authHeader)
	w.WriteAll(rows)
	w.Flush()
	if err := f.Close(); err != nil {
		return 0, err
	}
	return len(rows), os.Rename(tmp, filepath.Join(dir, fmt.Sprintf("%d.csv", start)))
}

func cmdScan(args []string) {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	from := fs.Uint64("from", 0, "first block")
	to := fs.Uint64("to", 0, "last block (inclusive)")
	data := fs.String("data", "data", "data directory")
	workers := fs.Int("workers", 3, "parallel chunks per endpoint")
	newest := fs.Bool("newest-first", false, "read the newest chunks first")
	passes := fs.Int("passes", 5, "how many times to go over chunks that failed")
	per := fs.Int("batch", 10, "blocks per RPC batch")
	fs.Parse(args)
	if *from == 0 || *to < *from {
		die("scan needs -from and -to")
	}
	dir := filepath.Join(*data, "auths")
	os.MkdirAll(dir, 0o755)
	urls := endpoints()
	if len(urls) == 0 {
		die("set ETH_RPC_URL or ETH_RPC_URLS")
	}
	var failed []string
	for pass := 1; pass <= *passes; pass++ {
		// Chunks are aligned to multiples of `chunk`, so reruns and wider windows reuse files.
		var starts []uint64
		for s := *from - *from%chunk; s <= *to; s += chunk {
			if _, err := os.Stat(filepath.Join(dir, fmt.Sprintf("%d.csv", s))); err != nil {
				starts = append(starts, s)
			}
		}
		if len(starts) == 0 {
			break
		}
		if *newest {
			sort.Slice(starts, func(i, j int) bool { return starts[i] > starts[j] })
		}
		fmt.Fprintf(os.Stderr, "pass %d: %d chunks of %d blocks to read, %d endpoints x %d workers\n", pass, len(starts), chunk, len(urls), *workers)
		var (
			mu      sync.Mutex
			done    int
			tuples  int
			wg      sync.WaitGroup
			jobs    = make(chan uint64)
			started = time.Now()
			perURL  = make([]int, len(urls))
		)
		failed = nil
		for w := 0; w < *workers*len(urls); w++ {
			wg.Add(1)
			go func(u int) {
				defer wg.Done()
				for s := range jobs {
					n, err := scanChunk(urls[u], dir, s, s+chunk-1, *per)
					mu.Lock()
					if err != nil {
						failed = append(failed, fmt.Sprintf("%d\tendpoint %d\t%v", s, u, err))
					} else {
						perURL[u]++
					}
					done++
					tuples += n
					if done%10 == 0 || done == len(starts) {
						el := time.Since(started).Seconds()
						ok := done - len(failed)
						eta := 0.0
						if ok > 0 {
							eta = el / float64(ok) * float64(len(starts)-done) / 3600
						}
						fmt.Fprintf(os.Stderr, "%s %d/%d chunks, %d tuples, %d failed, per endpoint %v, last chunk %d, %.1f blocks/s, about %.1f h left\n",
							time.Now().Format("2006-01-02 15:04"), done, len(starts), tuples, len(failed), perURL, s, float64(ok*chunk)/el, eta)
					}
					mu.Unlock()
				}
			}(w % len(urls))
		}
		for _, s := range starts {
			jobs <- s
		}
		close(jobs)
		wg.Wait()
		// Failed chunks have no file, so the next pass or a rerun retries them. They are also listed for the record.
		os.WriteFile(filepath.Join(*data, "scan-failed.txt"), []byte(strings.Join(failed, "\n")+"\n"), 0o644)
		if len(failed) == 0 {
			break
		}
		time.Sleep(time.Minute)
	}
	if len(failed) > 0 {
		die(fmt.Sprintf("%d chunks failed; rerun the same command to retry them", len(failed)))
	}
	fmt.Fprintln(os.Stderr, "scan complete")
}

// readAuths loads every tuple row whose block is within [from, to].
func readAuths(data string, from, to uint64) [][]string {
	files, _ := filepath.Glob(filepath.Join(data, "auths", "*.csv"))
	var rows [][]string
	for _, p := range files {
		s, err := strconv.ParseUint(strings.TrimSuffix(filepath.Base(p), ".csv"), 10, 64)
		if err != nil || s+chunk-1 < from || s > to {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			die(err.Error())
		}
		recs, err := csv.NewReader(f).ReadAll()
		f.Close()
		if err != nil {
			die(p + ": " + err.Error())
		}
		for _, r := range recs[1:] {
			if b, _ := strconv.ParseUint(r[0], 10, 64); b >= from && b <= to {
				rows = append(rows, r)
			}
		}
	}
	return rows
}

// missingChunks lists chunk starts inside [from, to] that have no file.
func missingChunks(data string, from, to uint64) (missing []uint64) {
	for s := from - from%chunk; s <= to; s += chunk {
		if _, err := os.Stat(filepath.Join(data, "auths", fmt.Sprintf("%d.csv", s))); err != nil {
			missing = append(missing, s)
		}
	}
	return
}

func cmdState(args []string) {
	fs := flag.NewFlagSet("state", flag.ExitOnError)
	from := fs.Uint64("from", 0, "first scanned block to include")
	to := fs.Uint64("to", 0, "last scanned block to include")
	blk := fs.Uint64("block", 0, "block at which state is read (must be >= -to)")
	data := fs.String("data", "data", "data directory")
	per := fs.Int("batch", 100, "accounts per RPC batch (3 calls each)")
	fs.Parse(args)
	if *blk < *to || *to < *from || *from == 0 {
		die("state needs -from, -to and -block, with block >= to")
	}
	seen := map[string]bool{}
	var auths []string
	for _, r := range readAuths(*data, *from, *to) {
		if a := r[8]; a != "" && !seen[a] {
			seen[a] = true
			auths = append(auths, a)
		}
	}
	sort.Strings(auths)
	tag := hexutil.EncodeUint64(*blk)
	out := filepath.Join(*data, fmt.Sprintf("state-%d.csv", *blk))
	f, err := os.Create(out + ".tmp")
	if err != nil {
		die(err.Error())
	}
	w := csv.NewWriter(f)
	w.Write([]string{"authority", "delegate", "code_bytes", "balance_wei", "nonce"})
	for i := 0; i < len(auths); i += *per {
		part := auths[i:min(i+*per, len(auths))]
		var reqs []rpcReq
		for _, a := range part {
			reqs = append(reqs,
				rpcReq{Method: "eth_getCode", Params: []any{a, tag}},
				rpcReq{Method: "eth_getBalance", Params: []any{a, tag}},
				rpcReq{Method: "eth_getTransactionCount", Params: []any{a, tag}})
		}
		res, err := retry(rpcURL, reqs)
		if err != nil {
			die(fmt.Sprintf("state read failed at account %d: %v", i, err))
		}
		for j, a := range part {
			var code hexutil.Bytes
			var bal hexutil.Big
			var nonce hexutil.Uint64
			if json.Unmarshal(res[3*j], &code) != nil || json.Unmarshal(res[3*j+1], &bal) != nil || json.Unmarshal(res[3*j+2], &nonce) != nil {
				die("cannot decode state of " + a)
			}
			delegate := ""
			if d, ok := types.ParseDelegation(code); ok {
				delegate = strings.ToLower(d.Hex())
			}
			w.Write([]string{a, delegate, strconv.Itoa(len(code)), (*big.Int)(&bal).String(), strconv.FormatUint(uint64(nonce), 10)})
		}
		if (i/(*per))%50 == 0 {
			fmt.Fprintf(os.Stderr, "%d/%d accounts\n", i+len(part), len(auths))
		}
	}
	w.Flush()
	f.Close()
	os.Rename(out+".tmp", out)
	fmt.Fprintf(os.Stderr, "wrote %s (%d accounts)\n", out, len(auths))
}

func ethStr(wei *big.Int) string {
	return new(big.Float).Quo(new(big.Float).SetInt(wei), big.NewFloat(1e18)).Text('f', 6)
}

func cmdReport(args []string) {
	fs := flag.NewFlagSet("report", flag.ExitOnError)
	from := fs.Uint64("from", 0, "first scanned block")
	to := fs.Uint64("to", 0, "last scanned block")
	blk := fs.Uint64("block", 0, "state block")
	data := fs.String("data", "data", "data directory")
	outDir := fs.String("out", "results", "output directory")
	fs.Parse(args)
	rows := readAuths(*data, *from, *to)
	missing := missingChunks(*data, *from, *to)

	// Tuples and signers seen in the window, per delegate named in the tuple.
	tuples := map[string]int{}
	unrecovered, otherChain := 0, 0
	lastAuth := map[string]string{} // authority -> delegate in its latest tuple (rows are not ordered across files, so compare blocks)
	lastBlock := map[string]uint64{}
	for _, r := range rows {
		tuples[r[6]]++
		if r[8] == "" {
			unrecovered++
			continue
		}
		if r[5] != "0" && r[5] != "1" {
			otherChain++
		}
		if b, _ := strconv.ParseUint(r[0], 10, 64); b >= lastBlock[r[8]] {
			lastBlock[r[8]], lastAuth[r[8]] = b, r[6]
		}
	}

	f, err := os.Open(filepath.Join(*data, fmt.Sprintf("state-%d.csv", *blk)))
	if err != nil {
		die(err.Error())
	}
	st, err := csv.NewReader(f).ReadAll()
	f.Close()
	if err != nil {
		die(err.Error())
	}
	type agg struct {
		accounts, zeroBal int
		bals              []*big.Int
	}
	per := map[string]*agg{}
	live, plain, contract, matchLast := 0, 0, 0, 0
	for _, r := range st[1:] {
		switch {
		case r[1] != "":
			live++
		case r[2] == "0":
			plain++
			continue
		default:
			contract++
			continue
		}
		if lastAuth[r[0]] == r[1] {
			matchLast++
		}
		a := per[r[1]]
		if a == nil {
			a = &agg{}
			per[r[1]] = a
		}
		bal, _ := new(big.Int).SetString(r[3], 10)
		a.accounts++
		a.bals = append(a.bals, bal)
		if bal.Sign() == 0 {
			a.zeroBal++
		}
	}
	var dels []string
	for d := range per {
		dels = append(dels, d)
	}
	sort.Slice(dels, func(i, j int) bool {
		if per[dels[i]].accounts != per[dels[j]].accounts {
			return per[dels[i]].accounts > per[dels[j]].accounts
		}
		return dels[i] < dels[j]
	})
	os.MkdirAll(*outDir, 0o755)
	name := filepath.Join(*outDir, fmt.Sprintf("census-%d-%d-at-%d.csv", *from, *to, *blk))
	of, err := os.Create(name)
	if err != nil {
		die(err.Error())
	}
	w := csv.NewWriter(of)
	w.Write([]string{"delegate", "class", "label", "label_source", "accounts_live", "eth_sum", "eth_median", "zero_balance_share", "tuples_in_window"})
	total := new(big.Int)
	for _, d := range dels {
		a := per[d]
		sort.Slice(a.bals, func(i, j int) bool { return a.bals[i].Cmp(a.bals[j]) < 0 })
		sum := new(big.Int)
		for _, b := range a.bals {
			sum.Add(sum, b)
		}
		total.Add(total, sum)
		// class, label and label_source are filled in by hand from primary sources.
		w.Write([]string{d, "", "", "", strconv.Itoa(a.accounts), ethStr(sum), ethStr(a.bals[len(a.bals)/2]),
			fmt.Sprintf("%.4f", float64(a.zeroBal)/float64(a.accounts)), strconv.Itoa(tuples[d])})
	}
	w.Flush()
	of.Close()

	fmt.Printf("window: blocks %d-%d (%d blocks), state at block %d\n", *from, *to, *to-*from+1, *blk)
	fmt.Printf("chunks not read inside the window: %d (of %d blocks each)\n", len(missing), chunk)
	fmt.Printf("authorization tuples: %d (signature not recoverable: %d; chain id other than 0 or 1: %d)\n", len(rows), unrecovered, otherChain)
	fmt.Printf("distinct authorities: %d\n", len(st)-1)
	fmt.Printf("  live delegation at state block: %d\n", live)
	fmt.Printf("    of which delegate equals the authority's latest tuple in the window: %d\n", matchLast)
	fmt.Printf("  no code (cleared, or tuple never applied): %d\n", plain)
	fmt.Printf("  other code: %d\n", contract)
	fmt.Printf("distinct live delegates: %d, ETH held by delegated accounts: %s\n", len(dels), ethStr(total))
	fmt.Printf("wrote %s\n\ntop delegates by live accounts:\n", name)
	for i, d := range dels {
		if i == 25 {
			break
		}
		a := per[d]
		sum := new(big.Int)
		for _, b := range a.bals {
			sum.Add(sum, b)
		}
		fmt.Printf("%s  accounts %7d  eth %14s  zero-balance %5.1f%%  tuples %7d\n", d, a.accounts, ethStr(sum),
			100*float64(a.zeroBal)/float64(a.accounts), tuples[d])
	}
}

func die(msg string) {
	fmt.Fprintln(os.Stderr, "error:", msg)
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		die("usage: census scan|state|report [flags]")
	}
	if rpcURL == "" && os.Args[1] == "state" {
		die("set ETH_RPC_URL")
	}
	switch os.Args[1] {
	case "scan":
		cmdScan(os.Args[2:])
	case "state":
		cmdState(os.Args[2:])
	case "report":
		cmdReport(os.Args[2:])
	default:
		die("unknown command " + os.Args[1])
	}
}
