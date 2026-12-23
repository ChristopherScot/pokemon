// The journey CI job runs this against a stack it starts itself. To run it
// by hand, see the README for the stack-up commands, then:
//   B=http://127.0.0.1:3001 node e2e/journey.js
import { chromium } from 'playwright'
const B = process.env.B || 'http://127.0.0.1:3001'
const errs=[]; let failed=0
const ok=(c,m)=>{ console.log((c?'  PASS ':'  FAIL ')+m); if(!c)failed++ }
const watch=(p,w)=>{ p.on('pageerror',e=>errs.push(w+': '+e.message))
  p.on('response',r=>{ if(r.status()>=500) errs.push(w+' '+r.status()+' '+r.url()) })
  // An out-of-band swap that finds no target is reported here and nowhere
  // else: htmx discards the fragment and the page just does not update.
  p.on('console',m=>{ if(/oobError/i.test(m.text())) errs.push(w+' '+m.text()) }) }

// page.js clears data-busy when no htmx request is outstanding. Waiting on
// it rather than on a duration: a fixed sleep is both slower than the page
// and, on a loaded machine, shorter than it.
const settled=(p,ms=15000)=>p.waitForFunction(
  ()=>!document.body.hasAttribute('data-busy'),null,{timeout:ms})
  .catch((e)=>{ notYet(e); fail('an htmx request was still outstanding after '+ms/1000+'s') })

// Where the journey is, so a failure names the turn and the step rather than
// surfacing as a bare Playwright timeout.
let where='setup'
const fail=(m)=>{ throw new Error(m) }
function step(s){ where=s; console.log(s) }
// A wait that times out means "not yet". Anything else, such as a crashed
// page or a predicate that throws, is a failure in its own right.
const notYet=(e)=>{ if(e?.name==='TimeoutError') return false; throw e }
const banner=async(p)=>(await p.locator('#banner').textContent()).trim()
// What a player would see, printed when the journey stops: where the page
// is, what its banner says and the board's last log lines. Read without
// waiting, so a page that is gone still reports.
const pages={}
async function seen(p){
  if(p.isClosed()) return 'closed'
  const [b,lines]=await p.evaluate(()=>[document.querySelector('#banner')?.textContent?.trim()??'(no banner)',
    [...document.querySelectorAll('#log > div')].slice(-3).map((d)=>d.textContent)]).catch((e)=>['(unreadable: '+e.message+')',[]])
  return p.url()+'\n    banner: '+b+lines.map((l)=>'\n    log: '+l).join('')
}

// A click sends the choice at once, and no request already on its way can
// land after it, so the server's own markup shows the choice within 3s or the
// board is broken: each repeated click is a FAIL. It still clicks again, up
// to five times, so the game goes on and the run shows what else breaks.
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

// The races between the board's requests, made certain rather than waited
// for: a request is held, before it reaches the server or once the server has
// answered, until the check releases it. Each check gets a battle of its own,
// opened without the UI, with the host to move.
const form=(o)=>Object.entries(o).flatMap(([k,v])=>[].concat(v).map((x)=>k+'='+encodeURIComponent(x))).join('&')
// Returns the host's page, and done() to close both trainers' contexts, so a
// check's battle stops polling once the check is over.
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
// Holds the next request `match` accepts until release(): before it reaches
// the server, or with the server's answer. A request the page cancels while
// it is held is simply dropped. `sent` settles once one is held; see out().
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
// Waits for a held request to leave the page, and fails the check if none
// does within 5s, rather than waiting forever for a request that never comes.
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
  // Held: the request that carries the choice, not a poll that got out first.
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
  // The first poll that gets out, or two ticks' worth if none does.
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

// A poll sent before the last turn can land after it and show the board as it
// was. Only a poll SENT from now on says whose turn it is.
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

// One turn, played the way a person would: the first pokemon the board
// offers as an attacker, and the attacker's damaging moves in turn. The
// target is the LAST one offered on turn 1, choosing over the one the board
// pre-selects, and the FIRST one after that, so each side's lead falls early
// and the game plays on with a fainted lead: the state in which a board that
// sends a fainted target has every turn refused. Offered no target at all, a
// player still presses attack, at whatever the button names: that is a FAIL,
// and playing on shows what it costs.
// Damaging moves always hit and deal at least 1 unless the target is
// immune, and cycling means an immunity costs a turn rather than stalling
// the game.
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
  // From the response, not the page: a stale poll may already have redrawn it.
  const now=body.match(/id="banner"[^>]*>([^<]*)</)?.[1]??''
  if(/your turn/.test(now)){
    const said=[...body.matchAll(/<div class="weak">([^<]*)<\/div>/g)].pop()
    fail('the server refused the turn: '+(said?said[1]:'(no reason shown)'))
  }
  // The newest damage float marks whoever this turn's attack hit. Its id
  // comes from the log entry's target field, not the wording of the log line,
  // and an immune target gets one too ("no effect"). floatsFor places a float
  // on every side with a pokemon of the target's name, so this relies on the
  // two teams sharing no species.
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
// settled() reads an attribute page.js sets. If that script fails to load
// the predicate is true from the first poll and every wait below becomes a
// no-op, so prove the signal exists before relying on it.
const sawBusy=h.waitForFunction(()=>document.body.hasAttribute('data-busy'),
  null,{timeout:5000}).then(()=>true,notYet)
// It can fail while the clicks below are still running, before anything
// awaits it. Handled now, its failure reaches the await, and so "FAILED at",
// instead of ending the process as an unhandled rejection.
sawBusy.catch(()=>{})
for(const n of ['pikachu','onix','gengar']) await h.click('#card-'+n)
ok(await sawBusy, 'the page reports when htmx is busy')
await settled(h)
ok(await h.locator('.slot.filled').count()===3, 'three slots filled after rapid clicks')
// The grid arrives as an out-of-band swap, and a broken one fails silently:
// the slots fill from the main swap either way, so only the cards show it.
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
// HX-Redirect navigates once the request has settled, so wait for the page.
await g.click('#ready')
ok(await g.waitForURL(new RegExp('/battle/'+id+'$'),{timeout:12000}).then(()=>true,notYet),
  'guest joined the battle')

step('3. both boards are live')
// The banner is polled every 1s, so settled() says nothing about it - there
// is no request in flight between polls. Wait for the text itself.
await h.waitForFunction(
  ()=>/your turn|waiting on/.test(document.querySelector('#banner').textContent),
  // A timeout is left for the assertion below to report.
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
// A guard against a game that has stopped making progress, not a game
// length. Damage varies only by its roll. Simulating these six pokemon and
// this targeting with services/pokedex's damage() and pokedex.json as of this
// commit gives 27 turns when every roll is the lowest (21 at the highest, and
// none longer than 27 in 200,000 random games), and at most 144 in any order
// of attackers and targets. Those figures move if either file changes; a cap
// left too low fails loudly below.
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
// The winner learned it from its own turn; the loser from a poll. Either may
// first see one stale poll, so wait for the end state rather than sample it.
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
