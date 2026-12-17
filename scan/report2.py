"""Census report from the tuple files and a bulk state read.
Usage: python3 report2.py <data dir> <block> <results dir> [sourcify.json]
Reads data/auths/*.csv (and data/topup/auths) and data/state-<block>/*.csv."""
import csv,glob,os,sys,collections,json,statistics
data,block,res=sys.argv[1],int(sys.argv[2]),sys.argv[3]
names=json.load(open(sys.argv[4])) if len(sys.argv)>4 else {}
POISON={a.lower() for a in ['0x7bafbC8C81159fDdF5e1b825D7BA88de0007E40a','0x0BcbfF74764Ca86325F0A3aCfC3deD47F2e7f9BE','0x74cAF5b391209B290064c248a0E71FF696CAcC1d','0x595739ad1f7F9DFCC6F2f6200F9441eCbACD40E7','0xe6B97aA1490c93c28A14D86C13C9dc9c950643ed']}
files=sorted(glob.glob(os.path.join(data,'auths','*.csv'))+glob.glob(os.path.join(data,'topup','auths','*.csv')),key=lambda p:int(os.path.basename(p)[:-4]))
latest={}; ntup=0; tup_del=collections.Counter(); lo=10**12; hi=0
for f in files:
    s=int(os.path.basename(f)[:-4])
    if s>=block: continue
    lo=min(lo,s); hi=max(hi,s)
    with open(f,newline='') as fh:
        r=csv.reader(fh); next(r,None)
        for row in r:
            ntup+=1; latest[row[8]]=row[6]; tup_del[row[6]]+=1
st={}
for f in glob.glob(os.path.join(data,'state-%d'%block,'*.csv')):
    with open(f,newline='') as fh:
        r=csv.reader(fh); next(r,None)
        for a,d,size,bal in r: st[a]=(d,int(size),int(bal))
missing=[a for a in latest if a not in st]
E=10**18
per=collections.defaultdict(list); nocode=other=match=0
for a in latest:
    if a not in st: continue
    d,size,bal=st[a]
    if d: per[d].append(bal); match+= (latest[a]==d)
    elif size==0: nocode+=1
    else: other+=1
live=sum(len(v) for v in per.values())
tot=sum(sum(v) for v in per.values())
def cls(d,v):
    z=sum(1 for b in v if b==0)/len(v)
    if d in POISON: return 'poisoning (Magicians 30651 list)'
    if (names.get(d) or [None,None])[1]=='Poisoner': return 'verified name "Poisoner"'
    if len(v)>=1000 and z>=0.99: return 'bulk, 99%+ empty'
    return 'other'
rows=[]
for d,v in per.items():
    v.sort(); n=len(v)
    rows.append(dict(delegate=d,cls=cls(d,v),name=((names.get(d) or ['none',None])[1] if (names.get(d) or ['none'])[0]!='none' else '') or '',accounts=n,eth=sum(v)/E,median=v[n//2]/E,zero=sum(1 for b in v if b==0),ge001=sum(1 for b in v if b>=E//1000),ge1=sum(1 for b in v if b>=E),tuples=tup_del[d]))
rows.sort(key=lambda r:-r['accounts'])
os.makedirs(res,exist_ok=True)
out=os.path.join(res,'census-at-%d.csv'%block)
with open(out,'w',newline='') as f:
    w=csv.writer(f); w.writerow(['delegate','class','verified_name_sourcify','accounts_live','eth_sum','eth_median','zero_balance_accounts','accounts_ge_0.001_eth','accounts_ge_1_eth','tuples'])
    for r in rows: w.writerow([r['delegate'],r['cls'],r['name'],r['accounts'],'%.4f'%r['eth'],'%.6f'%r['median'],r['zero'],r['ge001'],r['ge1'],r['tuples']])
print('chunks',len([f for f in files if int(os.path.basename(f)[:-4])<block]),'first',lo,'last',hi,'tuples',ntup)
print('distinct signers',len(latest),'state missing',len(missing))
print('live delegation',live,'no code',nocode,'other code',other,'delegate equals latest tuple',match)
print('distinct live delegates',len(per),'ETH on delegated accounts %.1f'%(tot/E))
allb=[b for v in per.values() for b in v]
print('zero balance',sum(1 for b in allb if b==0),'>=0.001 ETH',sum(1 for b in allb if b>=E//1000),'>=0.01',sum(1 for b in allb if b>=E//100),'>=1 ETH',sum(1 for b in allb if b>=E),'>=100',sum(1 for b in allb if b>=100*E))
bc=collections.defaultdict(lambda:[0,0,0.0,0])
for r in rows:
    x=bc[r['cls']]; x[0]+=1; x[1]+=r['accounts']; x[2]+=r['eth']; x[3]+=r['ge001']
for k,x in sorted(bc.items(),key=lambda kv:-kv[1][1]): print('class %-34s delegates %5d accounts %9d (%.1f%%) eth %.1f accounts>=0.001 %d'%(k,x[0],x[1],100*x[1]/live,x[2],x[3]))
print('top 30 by live accounts:')
for r in rows[:30]: print('  %s %-28s %-26s %8d zero %5.1f%% eth %10.1f ge0.001 %7d'%(r['delegate'],r['name'][:28],r['cls'][:26],r['accounts'],100*r['zero']/r['accounts'],r['eth'],r['ge001']))
print('top 15 by ETH:')
for r in sorted(rows,key=lambda r:-r['eth'])[:15]: print('  %s %-28s %8d eth %10.1f ge1 %d'%(r['delegate'],r['name'][:28],r['accounts'],r['eth'],r['ge1']))
