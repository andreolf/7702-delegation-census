"""Prints every distinct signer in the tuple files below <block> that has no row yet in data/state-<block>/.
Usage: python3 list_signers.py <data dir> <block> > new-signers.txt"""
import csv,glob,os,sys
data,block=sys.argv[1],int(sys.argv[2])
have=set()
for f in glob.glob(os.path.join(data,'state-%d'%block,'*.csv')):
    with open(f,newline='') as fh:
        r=csv.reader(fh); next(r,None)
        for row in r: have.add(row[0])
new=set()
for f in glob.glob(os.path.join(data,'auths','*.csv'))+glob.glob(os.path.join(data,'topup','auths','*.csv')):
    if int(os.path.basename(f)[:-4])>=block: continue
    with open(f,newline='') as fh:
        r=csv.reader(fh); next(r,None)
        for row in r:
            if row[8] not in have: new.add(row[8])
print('\n'.join(sorted(new)))
