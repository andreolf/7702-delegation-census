"""Spot-check of the bulk state read: 30 random accounts for each of the 20 largest
delegates, plus 30 with no code, re-read with plain eth_getCode and eth_getBalance.
Usage: ETH_RPC_URL=... python3 spotcheck.py <data dir> <block>"""
import os,sys,csv,glob,random,json,urllib.request,urllib.error,collections,time
url=os.environ['ETH_RPC_URL']; data,B=sys.argv[1],int(sys.argv[2])
by=collections.defaultdict(list)
for f in glob.glob(os.path.join(data,'state-%d'%B,'*.csv')):
    with open(f) as fh:
        r=csv.reader(fh); next(r)
        for a,d,size,bal in r: by[d].append((a,bal))
random.seed(B)
top=sorted([d for d in by if d],key=lambda d:-len(by[d]))[:20]
sample=[(d,a,bal) for d in top for a,bal in random.sample(by[d],30)]+[('',a,bal) for a,bal in random.sample(by[''],30)]
def one(m,p):
    last=''
    for k in range(12):
        try:
            j=json.loads(urllib.request.urlopen(urllib.request.Request(url,json.dumps({'jsonrpc':'2.0','id':1,'method':m,'params':p}).encode(),{'Content-Type':'application/json'}),timeout=30).read())
            if 'result' in j: return j['result']
            last=str(j.get('error'))[:80]
        except urllib.error.HTTPError as e: last='HTTP %d'%e.code
        except Exception as e: last=type(e).__name__
        time.sleep(2+3*k)
    raise SystemExit('rpc failed for %s: %s'%(m,last))
bad=0
for i,(d,a,bal) in enumerate(sample):
    want='0xef0100'+d[2:] if d else '0x'
    if one('eth_getCode',[a,hex(B)])!=want or int(one('eth_getBalance',[a,hex(B)]),16)!=int(bal): bad+=1
    time.sleep(0.2)
    if i%100==0: print(i,'checked, mismatches',bad,flush=True)
print('spot check: accounts',len(sample),'mismatches',bad,flush=True)
