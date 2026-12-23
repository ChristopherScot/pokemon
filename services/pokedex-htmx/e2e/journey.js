// See the README for local setup. Set B to the URL of the running front end.
import { chromium } from 'playwright'
const B = process.env.B || 'http://127.0.0.1:3001'
const errs=[]; let failed=0
const ok=(c,m)=>{ console.log((c?'  PASS ':'  FAIL ')+m); if(!c)failed++ }
const watch=(p,w)=>{ p.on('pageerror',e=>errs.push(w+': '+e.message))
  p.on('response',r=>{ if(r.status()>=500) errs.push(w+' '+r.status()+' '+r.url()) })
  // htmx logs a missing swap target to the console and drops the fragment.
  p.on('console',m=>{ if(/oobError/i.test(m.text())) errs.push(w+' '+m.text()) }) }

// Wait until page.js reports no pending requests.
const settled=(p,ms=15000)=>p.waitForFunction(
  ()=>!document.body.hasAttribute('data-busy'),null,{timeout:ms})
  .catch((e)=>{ notYet(e); fail('an htmx request was still outstanding after '+ms/1000+'s') })

// Include the current step or turn in the failure report.
let where='setup'
const fail=(m)=>{ throw new Error(m) }
function step(s){ where=s; console.log(s) }
// A timeout can mean the page needs more time. Rethrow all other errors.
const notYet=(e)=>{ if(e?.name==='TimeoutError') return false; throw e }
const banner=async(p)=>(await p.locator('#banner').textContent()).trim()
// Capture the URL, banner and last three log lines on failure.
// Use the current DOM without waiting for missing elements.
const pages={}
async function seen(p){
  if(p.isClosed()) return 'closed'
  const [b,lines]=await p.evaluate(()=>[document.querySelector('#banner')?.textContent?.trim()??'(no banner)',
    [...document.querySelectorAll('#log > div')].slice(-3).map((d)=>d.textContent)]).catch((e)=>['(unreadable: '+e.message+')',[]])
  return p.url()+'\n    banner: '+b+lines.map((l)=>'\n    log: '+l).join('')
}

// A poll sent before the click can restore the previous selection.
// Wait up to three seconds for the server to reflect the choice, then
// retry. Count repeats so a passing run still shows how often we retried.
let repeated=0
async function choose(p,what,click,shown,arg){
  for(let i=0;i<5;i++){
    await click()
    if(await p.waitForFunction(shown,arg,{timeout:3000}).then(()=>true,notYet)){ repeated+=i; return i }
  }
  fail('the board never showed '+what+' as chosen')
}

// Wait for a fresh poll. An earlier request may still show the previous turn.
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

// On turn one, override the default target. Aim at the first target
// after that to exercise turns with fainted leads. Cycle through damaging
// moves so one immunity can't stall the game. If target controls disappear,
// record the failure and try the attack button to see where the hit lands.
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
  // Read the turn response because a stale poll may have redrawn the board.
  const now=body.match(/id="banner"[^>]*>([^<]*)</)?.[1]??''
  if(/your turn/.test(now)){
    const said=[...body.matchAll(/<div class="weak">([^<]*)<\/div>/g)].pop()
    fail('the server refused the turn: '+(said?said[1]:'(no reason shown)'))
  }
  // Read the target slot from the latest damage number, including
  // "no effect" for immunity. floatsFor matches names on both sides,
  // so the test teams must have no species in common.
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
// If page.js failed to load, settled() would succeed immediately.
// Check that the first picks set data-busy.
const sawBusy=h.waitForFunction(()=>document.body.hasAttribute('data-busy'),
  null,{timeout:5000}).then(()=>true,notYet)
// Handle an early rejection during the clicks. The await below
// still reports it with the current step.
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
await g.click('#ready'); await settled(g)
ok(g.url().includes('/battle/'+id), 'guest joined the battle')

step('3. both boards are live')
// A gap between polls also counts as settled. Wait for the banner itself.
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
// Stop a stalled game. The original simulation of these teams took
// 27 turns at minimum damage and 21 at maximum damage. Leave room
// for changes to damage rolls and targeting.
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
// The winner sees the result in the turn response. The other player
// needs a poll, and either board may receive a stale reply first.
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

console.log('\nclicks repeated:', repeated)
console.log('ERRORS:', errs.length?errs:'none')
await br.close(); process.exit(failed||errs.length?1:0)
})().catch(async(e)=>{
  console.log('FAILED at '+where+': '+e.message)
  for(const [w,p] of Object.entries(pages)) console.log(w+': '+await seen(p))
  console.log(errs); process.exit(1)
})
