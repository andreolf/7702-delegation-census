"""Reads code prefix, code size and balance of many accounts in one eth_call,
by running a small loop as overridden code at a scratch address. Read-only."""
import json,os,sys,urllib.request,gzip,time
OPS=dict(PUSH0=0x5f,JUMPDEST=0x5b,CALLDATASIZE=0x36,LT=0x10,ISZERO=0x15,JUMPI=0x57,JUMP=0x56,DUP1=0x80,DUP2=0x81,DUP3=0x82,DUP4=0x83,DUP5=0x84,
 CALLDATALOAD=0x35,SHR=0x1c,SHL=0x1b,EXTCODECOPY=0x3c,EXTCODESIZE=0x3b,SWAP1=0x90,BALANCE=0x31,OR=0x17,ADD=0x01,MSTORE=0x52,POP=0x50,RETURN=0xf3)
def asm(prog):
    out=bytearray(); labels={}; fix=[]
    for t in prog:
        if isinstance(t,tuple) and t[0]=='label': labels[t[1]]=len(out); out.append(0x5b)
        elif isinstance(t,tuple) and t[0]=='push1': out+=bytes([0x60,t[1]])
        elif isinstance(t,tuple) and t[0]=='pushl': out.append(0x61); fix.append((len(out),t[1])); out+=b'\0\0'
        else: out.append(OPS[t])
    for pos,l in fix: out[pos:pos+2]=labels[l].to_bytes(2,'big')
    return bytes(out)
CODE=asm(['PUSH0','PUSH0',('label','loop'),'CALLDATASIZE','DUP2','LT','ISZERO',('pushl','end'),'JUMPI',
 'DUP1','CALLDATALOAD',('push1',96),'SHR',('push1',32),'PUSH0','DUP5','DUP4','EXTCODECOPY',
 'DUP1','EXTCODESIZE',('push1',224),'SHL','SWAP1','BALANCE','OR','DUP3',('push1',32),'ADD','MSTORE',
 ('push1',20),'ADD','SWAP1',('push1',64),'ADD','SWAP1',('pushl','loop'),'JUMP',('label','end'),'POP','PUSH0','RETURN'])
SCRATCH='0x00000000000000000000000000000000c0dec0de'
def call(url,addrs,block,gas=None,timeout=120):
    data='0x'+''.join(a[2:] for a in addrs)
    tx={'to':SCRATCH,'data':data}
    if gas: tx['gas']=hex(gas)
    body=json.dumps({'jsonrpc':'2.0','id':1,'method':'eth_call','params':[tx,hex(block),{SCRATCH:{'code':'0x'+CODE.hex()}}]}).encode()
    req=urllib.request.Request(url,body,{'Content-Type':'application/json','Accept-Encoding':'gzip','User-Agent':'census/1'})
    with urllib.request.urlopen(req,timeout=timeout) as r:
        raw=r.read()
        if r.headers.get('Content-Encoding')=='gzip': raw=gzip.decompress(raw)
    j=json.loads(raw)
    if 'error' in j: raise RuntimeError(str(j['error'])[:200])
    b=bytes.fromhex(j['result'][2:])
    if len(b)!=64*len(addrs): raise RuntimeError('short result %d for %d'%(len(b),len(addrs)))
    out=[]
    for i,a in enumerate(addrs):
        w0=b[64*i:64*i+32]; w1=int.from_bytes(b[64*i+32:64*i+64],'big')
        size=w1>>224; bal=w1&((1<<224)-1)
        dele='0x'+w0[3:23].hex() if size==23 and w0[:3]==b'\xef\x01\x00' else ''
        out.append((a,dele,size,bal))
    return out
if __name__=='__main__':
    print(CODE.hex())
