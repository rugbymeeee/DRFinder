import json,csv,collections,sys
# Usage : cd ~/Downloads/DRFinder_tests && drfinder . --json > res.json ; python3 score.py res.json
d=json.load(open(sys.argv[1]))
res=collections.defaultdict(set)
for r in d['findings']: res[r['file'].removeprefix('./')].add(r['label'])
errs={e['file'].removeprefix('./') for e in d['errors']}
ok=collections.Counter(); bad=collections.defaultdict(list)
for m in csv.DictReader(open('attendus.csv',encoding='utf-8-sig'),delimiter=';'):
  f,a,t=m['fichier'],m['attendu'],m['type']; got=res.get(f,set())
  if a=='AUCUN': good=not got
  elif a=='ERREUR': good=f in errs
  elif a=='IGNORE': good=not got and f not in errs
  else: good=all(x in got for x in a.split(' + '))
  key=(m['langue'],t.split(' (')[0] if 'docx texte' in t else t)
  ok[key]+=good
  if not good: bad[key].append(f"{f.split('/')[-1]} attendu={a} obtenu={sorted(got) or '-'}")
T=sum(ok.values()); N=T+sum(len(v) for v in bad.values()); print(f"TOTAL {T}/{N}")
for k,v in bad.items():
  print('ÉCHECS',k); [print('   ',x) for x in v]
