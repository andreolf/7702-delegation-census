"""Bulk state read for the census: code prefix, code size and balance of every
signer at one fixed block, 10,000 accounts per eth_call (see statecall.py).
Usage: ETH_RPC_URL=... python3 state_bulk.py <authorities.txt> <block> <outdir> [prefix]
Use a new prefix for each later list of extra signers, so file names do not collide.
Resumable: one CSV per batch, existing files are skipped. Read-only."""
import os,sys,csv,time,concurrent.futures as cf
sys.path.insert(0,os.path.dirname(os.path.abspath(__file__)))
import statecall as sc
url=os.environ['ETH_RPC_URL']; src,block,out=sys.argv[1],int(sys.argv[2]),sys.argv[3]
N=10000; os.makedirs(out,exist_ok=True); pre=sys.argv[4] if len(sys.argv)>4 else ''
auths=[l.strip() for l in open(src) if l.strip()]
batches=[(i,auths[i:i+N]) for i in range(0,len(auths),N)]
def work(b):
    i,a=b; p=os.path.join(out,'%s%09d.csv'%(pre,i))
    if os.path.exists(p): return 0
    for attempt in range(8):
        try:
            r=sc.call(url,a,block); break
        except Exception as e:
            err=type(e).__name__; time.sleep(2+attempt*5)
    else:
        return -1
    with open(p+'.tmp','w',newline='') as f:
        w=csv.writer(f); w.writerow(['authority','delegate','code_bytes','balance_wei'])
        for x in r: w.writerow(x)
    os.rename(p+'.tmp',p); return len(a)
done=fail=0; t=time.time()
with cf.ThreadPoolExecutor(3) as ex:
    for k,n in enumerate(ex.map(work,batches)):
        if n<0: fail+=1
        else: done+=n
        if k%50==0: print(time.strftime('%H:%M'),k,'/',len(batches),'batches, failed',fail,flush=True)
print('finished: batches',len(batches),'failed',fail,'accounts read this run',done,'secs',int(time.time()-t),flush=True)
