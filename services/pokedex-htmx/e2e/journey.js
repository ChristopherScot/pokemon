import { chromium } from 'playwright'
const B = process.env.B || 'http://127.0.0.1:3001'
const errs=[]; let failed=0
const ok=(c,m)=>{ console.log((c?'  PASS ':'  FAIL ')+m); if(!c)failed++ }
const watch=(p,w)=>{ p.on('pageerror',e=>errs.push(w+': '+e.message))
  p.on('response',r=>{ if(r.status()>=500) errs.push(w+' '+r.status()+' '+r.url()) })
  // htmx logs a missing swap target to the console and drops the fragment.
  p.on('console',m=>{ if(/oobError/i.test(m.text())) errs.push(w+' '+m.text()) }) }

const settled=(p,ms=15000)=>p.waitForFunction(
  ()=>!document.body.hasAttribute('data-busy'),null,{timeout:ms})
  .catch((e)=>{ notYet(e); fail('an htmx request was still outstanding after '+ms/1000+'s') })

let where='setup'
const fail=(m)=>{ throw new Error(m) }
function step(s){ where=s; console.log(s) }
const notYet=(e)=>{ if(e?.name==='TimeoutError') return false; throw e }
const banner=async(p)=>(await p.locator('#banner').textContent()).trim()
const pages={}
async function seen(p){
  if(p.isClosed()) return 'closed'
  const [b,lines]=await p.evaluate(()=>[document.querySelector('#banner')?.textContent?.trim()??'(no banner)',
    [...document.querySelectorAll('#log > div')].slice(-3).map((d)=>d.textContent)]).catch((e)=>['(unreadable: '+e.message+')',[]])
  return p.url()+'\n    banner: '+b+lines.map((l)=>'\n    log: '+l).join('')
}

// A repeat counts as a failure. Try up to five times so the test can
// still check the rest of the battle.
let repeated=0
async function choose(p,what,click,shown,arg){
  for(let i=0;i<5;i++){
    await click()
    if(await p.waitForFunction(shown,arg,{timeout:3000}).then(()=>true,notYet)){
      if(i) ok(false, where+': the board showed '+what+' only after '+(i+1)+' clicks')
      repeated+=i; return i
    }
  }
  fail('the board never showed '+what+' as chosen')
}

const form=(o)=>Object.entries(o).flatMap(([k,v])=>[].concat(v).map((x)=>k+'='+encodeURIComponent(x))).join('&')
// Give each race a fresh battle with the host to move. Close both
// contexts afterward to stop polling.
async function raceBoard(br){
  const [hc,gc]=[await br.newContext({ignoreHTTPSErrors:true}),await br.newContext({ignoreHTTPSErrors:true})]
  const done=async()=>{ await hc.close(); await gc.close() }
  const post=(c,path,o)=>c.request.post(B+path,{data:form(o),maxRedirects:0,
    headers:{'content-type':'application/x-www-form-urlencoded'}})
  const n=()=>'r'+Math.floor(Math.random()*99999)
  const made=await post(hc,'/battle/register',{name:n(),team:['pikachu','onix','gengar'],commit:'1'})
  const id=(made.headers()['hx-redirect']??'').split('/').pop()
  if(!id) fail('could not open a battle: '+made.status())
  await post(gc,'/battle/register',{name:n(),team:['charizard','blastoise','venusaur'],join:id})
  const p=await hc.newPage(); watch(p,'RACE')
  await p.goto(B+'/battle/'+id,{waitUntil:'networkidle'})
  if(!/your turn/.test(await banner(p))) fail('the host of a new battle is not to move: '+await banner(p))
  return {p,done}
}
const isBoard=(r)=>r.method()==='GET'&&new URL(r.url()).pathname.endsWith('/board')
const isTurn=(r)=>r.method()==='POST'&&r.url().endsWith('/turn')
// Hold the first match until release(). By default, pause after the
// server replies. Use beforeServer to delay sending the request instead.
async function hold(p,match,beforeServer=false){
  let release,held,taken=false
  const gate=new Promise((r)=>{release=r}), sent=new Promise((r)=>{held=r})
  await p.route('**/*',async(route)=>{
    if(taken||!match(route.request())) return route.fallback()
    taken=true
    try{
      if(beforeServer){ held(); await gate; return await route.continue() }
      const res=await route.fetch(); held(); await gate
      await route.fulfill({response:res})
    }catch{ /* cancelled by the page */ }
  })
  return {sent,release}
}
// Fail if the test never reaches the point where hold() pauses the request.
async function out(h,what){
  let timer
  const late=new Promise((_,no)=>{ timer=setTimeout(()=>no(new Error('no '+what+' left the page within 5s')),5000) })
  try{ await Promise.race([h.sent,late]) }finally{ clearTimeout(timer) }
}
const turnLands=(p)=>Promise.race([
  p.waitForResponse((r)=>isTurn(r.request()),{timeout:10000}).then(()=>true,notYet),
  p.waitForEvent('requestfailed',{predicate:isTurn,timeout:10000}).then(()=>false,notYet)])
const board=(p)=>p.evaluate(()=>({boards:document.querySelectorAll('#board').length,
  banner:document.querySelector('#banner').textContent,
  target:document.querySelector('input[name="target"]:checked')?.value??null,
  go:document.querySelector('#go')?.textContent??null, goOff:document.querySelector('#go')?.disabled??null}))
const targetNames=async(p)=>(await p.locator('[id^="mon-them-"] .name').allTextContents()).map((x)=>x.trim())

async function races(br){
  where='races: a choice and a poll already on its way'
  let {p,done}=await raceBoard(br), h=await hold(p,isBoard)
  await out(h,'poll')
  ok((await board(p)).goOff===false,'a poll on its way leaves the attack button usable')
  await p.click('#mon-them-2')
  let names=await targetNames(p)
  h.release(); await settled(p); await p.waitForTimeout(1200)
  let b=await board(p)
  ok(b.target==='2' && b.go==='attack '+names[2],
    'a poll already on its way when a target is chosen does not undo the choice: '+JSON.stringify(b))
  await done()

  where='races: attacking before the board has caught up with a choice'
  // Match the new target so an earlier poll cannot satisfy the check.
  ;({p,done}=await raceBoard(br)); h=await hold(p,(r)=>isBoard(r)&&new URL(r.url()).searchParams.get('target')==='2')
  const sent=[]; p.on('request',(r)=>{ if(isTurn(r)) sent.push(new URLSearchParams(r.postData()).get('target')) })
  await p.click('#mon-them-2'); await out(h,'board request carrying the choice')
  names=await targetNames(p)
  const label=(await p.locator('#go').textContent()).trim()
  await p.click('#go',{force:true,timeout:2000}).catch(notYet); await p.waitForTimeout(300)
  const went=sent.map((t)=>'attack '+names[Number(t)])
  ok(went.every((x)=>x===label),
    'an attack before the board catches up sends nothing, or the target the button names: it said '
    +JSON.stringify(label)+' and sent '+JSON.stringify(went))
  h.release(); await settled(p)
  b=await board(p)
  if(!sent.length) ok(b.go==='attack '+names[2] && b.goOff===false,
    'once the board catches up, the button names the choice and can be pressed: '+JSON.stringify(b))
  await done()

  where='races: attacking with a poll on its way'
  ;({p,done}=await raceBoard(br)); h=await hold(p,isBoard)
  await out(h,'poll')
  const landed=turnLands(p); await p.click('#go')
  ok(await landed,'the turn lands')
  await p.waitForFunction(()=>/waiting on/.test(document.querySelector('#banner').textContent),null,{timeout:5000}).catch(notYet)
  ok((await board(p)).boards===1,'and its answer replaces the board rather than landing inside it')
  h.release(); await settled(p)
  ok(/waiting on/.test(await banner(p)),
    'a poll on its way when attack is clicked does not redraw the board as it was: '+await banner(p))
  await done()

  where='races: a poll while the turn is on its way'
  ;({p,done}=await raceBoard(br))
  let t=await hold(p,isTurn,true); h=await hold(p,isBoard)
  let lands=turnLands(p); await p.click('#go'); await out(t,'turn')
  // Allow two polling intervals in case the pending turn blocks both ticks.
  await Promise.race([h.sent,p.waitForTimeout(2500)])
  t.release(); ok(await lands,'the turn lands')
  h.release(); await settled(p)
  ok(/waiting on/.test(await banner(p)),
    'a poll sent while the turn is on its way does not redraw the board as it was: '+await banner(p))
  await done()

  where='races: a choice while the turn is on its way'
  ;({p,done}=await raceBoard(br)); t=await hold(p,isTurn,true)
  lands=turnLands(p); await p.click('#go'); await out(t,'turn')
  await p.click('#mon-them-2',{force:true,timeout:2000}).catch(notYet)
  t.release()
  ok(await lands,'a target clicked while the turn is on its way does not cancel the turn')
  await settled(p)
  ok(/waiting on/.test(await banner(p)),'and the board shows the turn taken: '+await banner(p))
  await done()
}

// The opponent's page may have polled before the last attack. Wait for
// a fresh request before checking whose turn it is.
async function myTurnArrives(p){
  const until=Date.now()+15000
  while(Date.now()<until){
    const req=await p.waitForRequest((r)=>r.url().includes('/board'),
      {timeout:Math.max(1,until-Date.now())}).catch(notYet)
    if(!req) break
    await req.response(); await settled(p)
    if(/your turn/.test(await banner(p))) return
  }
  fail('the board never said "your turn"')
}

// Change the first target to exercise selection. Then use the first eligible
// target even after the lead faints. Rotate moves to avoid a stalemate from
// type immunity.
const used={}
async function playTurn(p,who,n){
  const say=(s)=>{ where='turn '+n+' ('+who+'): '+s }
  say('reading the board')
  const offered=async(name)=>p.locator('input[name="'+name+'"]').evaluateAll(
    (els)=>els.map((e)=>Number(e.value)))
  const attackers=await offered('attacker'), targets=await offered('target')
  const preset=await p.locator('input[name="target"][checked]').evaluateAll(
    (els)=>els.map((e)=>Number(e.value)))
  if(!attackers.length) fail('no attacker is offered')
  const a=attackers[0]
  const aName=(await p.locator('#mon-me-'+a+' .name').textContent()).trim()

  say('choosing '+aName+' to attack')
  let redo=await choose(p,aName+' as the attacker',()=>p.click('#mon-me-'+a),
    (x)=>document.querySelector('#pick-who')?.textContent===x, aName)
  const damaging=await p.locator('label.movebtn').evaluateAll((ls)=>ls
    .filter((l)=>Number(l.querySelector('span')?.textContent)>0)
    .map((l)=>Number(l.id.slice('move-'.length))))
  if(!damaging.length) fail(aName+' has no damaging move')
  const m=damaging[(used[who]=(used[who]??-1)+1)%damaging.length]
  const mName=(await p.locator('#move-'+m).textContent()).trim().split(/\s+/)[0]

  let t
  if(targets.length) t=n===1?targets[targets.length-1]:targets[0]
  else {
    ok(false,'turn '+n+' ('+who+'): the board offers a target')
    if(!await p.locator('#go').count()) fail('no target is offered, and no attack button')
    const named=(await p.locator('#go').textContent()).trim().replace(/^attack /,'')
    t=(await p.locator('[id^="mon-them-"] .name').allTextContents()).map((x)=>x.trim()).indexOf(named)
    if(t<0) fail('the attack button names no pokemon on the board: '+JSON.stringify(named))
  }
  const tName=(await p.locator('#mon-them-'+t+' .name').textContent()).trim()
  const overPreset=targets.length>0 && preset[0]!==t
  const aim=targets.length?' and '+tName+' as the target':''
  say('choosing '+mName+aim+(overPreset?', over the pre-selected target':''))
  redo+=await choose(p,mName+aim,
    async()=>{ await p.click('#move-'+m); if(targets.length) await p.click('#mon-them-'+t) },
    ([m,x,y])=>document.querySelector('#move-'+m)?.classList.contains('sel')
      && document.querySelector('#go')?.textContent==='attack '+x
      && document.querySelector('#pick-who')?.textContent===y, [m,tName,aName])

  say('attacking '+tName)
  const [res]=await Promise.all([
    p.waitForResponse((r)=>r.url().endsWith('/turn')&&r.request().method()==='POST'),
    p.click('#go')])
  const body=await res.text()
  await settled(p)
  // Check the turn response before a later poll clears any rejection.
  const now=body.match(/id="banner"[^>]*>([^<]*)</)?.[1]??''
  if(/your turn/.test(now)){
    const said=[...body.matchAll(/<div class="weak">([^<]*)<\/div>/g)].pop()
    fail('the server refused the turn: '+(said?said[1]:'(no reason shown)'))
  }
  // Use distinct teams. floatsFor matches target names on both sides, so a
  // shared species would make the hit ambiguous.
  const hit=[...body.matchAll(/id="f-(\d+)-(me|them)-(\d+)">([^<]*)</g)]
    .map((x)=>({at:Number(x[1]),slot:x[2]+'-'+x[3],text:x[4]})).sort((x,y)=>y.at-x.at)[0]
  if(hit?.slot!=='them-'+t)
    fail('the attack did not land on '+tName+': the newest hit is on '+(hit?.slot??'nobody'))
  console.log('  turn '+n+' ('+who+'): '+aName+' -> '+tName+' with '+mName+': '+hit.text
    +(redo?' ('+redo+' click'+(redo>1?'s':'')+' repeated)':''))
  return { overPreset, won: /you win/.test(now), banner: now }
}

;(async()=>{
const br=await chromium.launch({ignoreHTTPSErrors:true})
const c1=await br.newContext({ignoreHTTPSErrors:true}), c2=await br.newContext({ignoreHTTPSErrors:true})
const h=await c1.newPage(), g=await c2.newPage()
watch(h,'HOST'); watch(g,'GUEST'); pages.HOST=h; pages.GUEST=g
const hn='h'+Math.floor(Math.random()*99999), gn='g'+Math.floor(Math.random()*99999)

step('1. host: pick a team as a new visitor, then register when asked')
await h.goto(B+'/',{waitUntil:'networkidle'})
// Without page.js, settled() would pass before the first pick reached the
// server.
const sawBusy=h.waitForFunction(()=>document.body.hasAttribute('data-busy'),
  null,{timeout:5000}).then(()=>true,notYet)
// Handle rejection during the clicks. The later await reports it with the
// step.
sawBusy.catch(()=>{})
for(const n of ['pikachu','onix','gengar']) await h.click('#card-'+n)
ok(await sawBusy, 'the page reports when htmx is busy')
await settled(h)
ok(await h.locator('.slot.filled').count()===3, 'three slots filled after rapid clicks')
// Check the cards separately. Slots can fill even if the grid swap failed.
ok(await h.locator('.card.picked').count()===3, 'and the three cards show as picked')
await h.click('#ready'); await settled(h)
ok(await h.locator('#name-dialog').count()>0, 'asked for a name')
await h.fill('#trainer-name',hn); await h.click('#name-dialog button[type=submit]')
await h.waitForURL(/\/battle\//,{timeout:12000})
const id=new URL(h.url()).pathname.split('/').pop()
ok(true,'landed on battle '+id)
ok(!/Pick your team/.test(await h.locator('body').innerText()), 'not asked for a team again')

step('2. guest: register in the lobby, then join from it')
await g.goto(B+'/battle',{waitUntil:'networkidle'})
await g.fill('#name',gn); await g.click('#reg'); await settled(g)
ok(/you are/.test(await g.locator('body').innerText()), 'registered')
await g.waitForSelector('#w-'+id,{timeout:12000})
await g.click('#w-'+id+' a.btn'); await g.waitForLoadState('networkidle')
ok(new URL(g.url()).search.includes('join='+id), 'on the pick page for that battle')
for(const n of ['charizard','blastoise','venusaur']) await g.click('#card-'+n)
await settled(g)
ok(await g.locator('.slot.filled').count()===3, 'guest got three slots')
ok(await g.locator('.card.picked').count()===3, 'and the guest cards show as picked')
// The join request can finish before the browser follows HX-Redirect.
await g.click('#ready')
ok(await g.waitForURL(new RegExp('/battle/'+id+'$'),{timeout:12000}).then(()=>true,notYet),
  'guest joined the battle')

step('3. both boards are live')
// A gap between polls also counts as settled. Wait for the banner itself.
await h.waitForFunction(
  ()=>/your turn|waiting on/.test(document.querySelector('#banner').textContent),
  null,{timeout:15000}).catch(notYet)
const hb=(await h.locator('#banner').textContent()).trim()
ok(!/waiting for an opponent/.test(hb), 'host sees the join: '+JSON.stringify(hb))

step('4. host takes a turn, choosing a target other than the pre-selected one')
const first=await playTurn(h,'host',1)
ok(first.overPreset, 'the host chose a target the board did not pre-select')
ok(/waiting on/.test(first.banner), 'turn passed to the guest')

step('5. host wanders back to the pokedex mid-game, then returns')
await h.goto(B+'/',{waitUntil:'networkidle'})
const back=await h.locator('a.battle-link[href="/battle/'+id+'"]').count()
ok(back>0,'the pokedex offers a way back to the battle')
if(back){ await h.click('a.battle-link[href="/battle/'+id+'"]'); await settled(h) }
ok(h.url().endsWith('/battle/'+id), 'back on the battle')
ok(await h.locator('.mon').count()===6, 'the board is intact')

step('6. play on until someone wins')
const CAP=150
const players={host:[h,'guest'],guest:[g,'host']}
let who='guest', n=2
for(;;n++){
  if(n>CAP){ where='turn '+n; fail('no winner after '+CAP+' turns') }
  where='turn '+n+' ('+who+'): waiting for "your turn"'
  await myTurnArrives(players[who][0])
  if((await playTurn(players[who][0],who,n)).won) break
  who=players[who][1]
}
const [w,l]=[players[who][0],players[players[who][1]][0]], wName=who==='host'?hn:gn
ok(true, who+' won on turn '+n)
// The winner sees the result in the turn response. The other player needs a
// poll.
const ended=(p,text)=>p.waitForFunction((x)=>{
  const b=document.querySelector('#board')
  return b && !b.hasAttribute('hx-trigger') && document.querySelector('#banner').textContent.includes(x)
},text,{timeout:15000}).then(()=>true,notYet)
where='after the game'
ok(await ended(w,'you win') && await ended(l,wName+' wins'),
  'both boards name the winner, and neither renders a poll')
const polls=[w,l].map((p)=>{ let c=0; p.on('request',(r)=>{ if(r.url().includes('/board')) c++ }); return ()=>c })
await w.waitForTimeout(2500)
ok(polls.every((c)=>c()===0), 'and neither keeps polling')

step('7. the board\'s requests race, and the newest wins')
await races(br)

console.log('\nclicks repeated:', repeated)
console.log('ERRORS:', errs.length?errs:'none')
await br.close(); process.exit(failed||errs.length?1:0)
})().catch(async(e)=>{
  console.log('FAILED at '+where+': '+e.message)
  for(const [w,p] of Object.entries(pages)) console.log(w+': '+await seen(p))
  console.log(errs); process.exit(1)
})
