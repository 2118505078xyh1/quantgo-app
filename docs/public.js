function isNum(v){return typeof v==='number'&&!isNaN(v)}
function pct(v){return isNum(v)?((v>=0?'+':'')+(v*100).toFixed(2)+'%'):'-'}
function num(v,d){return isNum(v)?v.toFixed(d===undefined?2:d):'-'}
function clsPct(v){if(!isNum(v))return 'muted';return v>=0?'up':'dn'}
function sgnNum(v){return isNum(v)?((v>=0?'+':'')+(v/10000).toFixed(0)+'%'):'-'}
function tile(l,v,c,sm){return '<div class="tile"><div class="tl">'+l+'</div><div class="tv'+(sm?' sm':'')+' '+(c||'')+'">'+v+'</div></div>'}
function drawChart(id,lines,dates,height){
  var cv=document.getElementById(id); if(!cv) return;
  var W=cv.clientWidth||680,H=height||200,dpr=Math.min(window.devicePixelRatio||1,2);
  cv.width=Math.round(W*dpr);cv.height=Math.round(H*dpr);cv.style.width='100%';cv.style.height=H+'px';
  var ctx=cv.getContext('2d');ctx.setTransform(dpr,0,0,dpr,0,0);ctx.clearRect(0,0,W,H);
  var L=54,R=10,T=16,B=24,n=lines[0].data.length;if(!n)return;
  var lo=1e30,hi=-1e30;lines.forEach(function(ln){ln.data.forEach(function(v){if(v<lo)lo=v;if(v>hi)hi=v})});
  if(!(hi>lo))hi=lo+1;var pad=(hi-lo)*0.08;hi+=pad;lo-=pad;
  ctx.font='11px sans-serif';
  for(var g=0;g<=4;g++){var gy=T+(H-T-B)*g/4,gv=hi-(hi-lo)*g/4;ctx.strokeStyle='#e6e2d8';ctx.lineWidth=1;ctx.beginPath();ctx.moveTo(L,gy);ctx.lineTo(W-R,gy);ctx.stroke();ctx.fillStyle='#6b7280';ctx.textAlign='right';ctx.fillText(gv.toFixed(2),L-5,gy+3)}
  if(dates&&dates.length>=n){ctx.fillStyle='#6b7280';ctx.textAlign='center';[0,Math.floor((n-1)/2),n-1].forEach(function(idx){var x=L+(W-L-R)*(n>1?idx/(n-1):0);ctx.fillText(dates[idx],x,H-7)})}
  lines.forEach(function(ln){ctx.strokeStyle=ln.color;ctx.lineWidth=ln.width||1.8;ctx.beginPath();for(var i=0;i<n;i++){var x=L+(W-L-R)*(n>1?i/(n-1):0);var y=T+(H-T-B)*(hi-ln.data[i])/(hi-lo);if(i===0)ctx.moveTo(x,y);else ctx.lineTo(x,y)}ctx.stroke()});
  var lx=L+2;lines.forEach(function(ln){ctx.fillStyle=ln.color;ctx.textAlign='left';ctx.fillText('■ '+ln.name,lx,12);lx+=16+ln.name.length*11});
}
function drawYears(p){
  var g=document.getElementById('yeargrid'); if(!g) return;
  var c=p.curve||{}; var ds=c.dates||[], ss=c.strategy||[], bb=c.bench||[];
  if(!ds.length) return;
  var exact={}; (p.yearly||[]).forEach(function(y){exact[String(y.year)]=y});
  var years={}; for(var i=0;i<ds.length;i++){var y=String(ds[i]).slice(0,4); if(!years[y]) years[y]={i0:i,i1:i}; years[y].i1=i;}
  var order=Object.keys(years).sort(); g.innerHTML='';
  order.forEach(function(y){
    var r=years[y], a=ss[r.i0], b=bb[r.i0], retS, retB;
    if(exact[y]){retS=exact[y].strategy;retB=exact[y].bench}else{retS=a>0?ss[r.i1]/a-1:0;retB=b>0?bb[r.i1]/b-1:0}
    var card=document.createElement('div'); card.className='ycard';
    card.innerHTML='<div class="ytitle">'+y+'　组合 '+pct(retS)+'　基准 '+pct(retB)+'</div><canvas id="cv-y-'+y+'" style="height:150px"></canvas>';
    g.appendChild(card);
  });
  order.forEach(function(y){
    var r=years[y], a=ss[r.i0], b=bb[r.i0], sArr=[],bArr=[],dArr=[];
    for(var i=r.i0;i<=r.i1;i++){dArr.push(ds[i]);sArr.push(a>0?ss[i]/a:1);bArr.push(b>0?bb[i]/b:1)}
    drawChart('cv-y-'+y,[{name:'组合',color:'#1f4e79',data:sArr},{name:'基准',color:'#b07a2a',data:bArr}],dArr,150);
  });
}
function rollingVol(p){
  var c=p.curve||{}, ss=c.strategy||[]; var n=ss.length; if(n<4)return NaN;
  var first=Math.max(1,n-20), rets=[];
  for(var i=first;i<n;i++){if(ss[i-1]>0)rets.push(ss[i]/ss[i-1]-1)}
  if(rets.length<3)return NaN;
  var m=0;rets.forEach(function(x){m+=x});m/=rets.length;
  var v=0;rets.forEach(function(x){v+=(x-m)*(x-m)});
  v=Math.sqrt(v/(rets.length-1));
  var step=Math.max(1,Math.round((n-1)/320));
  return v*Math.sqrt(244/step);
}
function heatCell(v,maxAbs){
  if(!isNum(v)) return '<td style="background:#f3f1ea;color:#9aa0a6">-</td>';
  const a=Math.min(1,Math.pow(Math.abs(v)/Math.max(maxAbs,1e-9),0.6));
  if(v>0){const al=0.10+0.72*a;const fg=al>0.55?'#fff':'#7a2018';return '<td style="background:rgba(192,57,43,'+al.toFixed(2)+');color:'+fg+'">'+pct(v)+'</td>'}
  if(v<0){const al=0.10+0.72*a;const fg=al>0.55?'#fff':'#155c3b';return '<td style="background:rgba(30,126,79,'+al.toFixed(2)+');color:'+fg+'">'+pct(v)+'</td>'}
  return '<td style="background:#eeeae0;color:#6b7280">0.00%</td>';
}
function renderHeatmap(p){
  const ms=p.monthly||[]; if(!ms.length) return '';
  const years=Array.from(new Set(ms.map(function(r){return String(r.month).slice(0,4)}))).sort();
  const byMonth={}; ms.forEach(function(r){byMonth[r.month]=r.strategy});
  const yMap={}; (p.yearly||[]).forEach(function(y){yMap[String(y.year)]=y.strategy});
  const ddMap=p.yearly_mdd||{};
  const vals=[]; ms.forEach(function(r){if(isNum(r.strategy)) vals.push(Math.abs(r.strategy))});
  const maxAbs=Math.max.apply(null,vals.concat([0.01]));
  let html='<section class="card pf heat"><div class="heat-title">月度收益热力图</div> <span class="heat-sub">组合策略月度收益 · '+years[0]+'–'+years[years.length-1]+'</span><div class="heatwrap"><table><tr><th>月份</th>';
  years.forEach(function(y){html+='<th>'+y+'</th>'});
  html+='<th>月均</th></tr>';
  for(let m=1;m<=12;m++){
    const mm=(m<10?'0':'')+m; let sum=0,cnt=0; let cells='';
    years.forEach(function(y){
      const v=byMonth[y+'-'+mm];
      if(isNum(v)){sum+=v;cnt++}
      cells+=heatCell(v,maxAbs);
    });
    const avg=cnt?sum/cnt:NaN;
    html+='<tr><td>'+(m===1?'1月':m+'月')+'</td>'+cells+'<td style="background:#efece3;color:#3d4652">'+(isNum(avg)?pct(avg):'-')+'</td></tr>';
  }
  // 全年
  let ys=0,yc=0; let ycells='';
  years.forEach(function(y){const v=yMap[y]; if(isNum(v)){ys+=v;yc++} ycells+=heatCell(v,maxAbs)});
  html+='<tr class="total"><td>全年</td>'+ycells+'<td style="background:#efece3;color:#3d4652">'+(yc?pct(ys/yc):'-')+'</td></tr>';
  // 最大回撤
  let ds=0,dc=0; let dcells='';
  years.forEach(function(y){const v=ddMap[y]; if(isNum(v)){ds+=v;dc++} dcells+=heatCell(v,maxAbs)});
  html+='<tr class="dd"><td>最大回撤</td>'+dcells+'<td style="background:#efece3;color:#3d4652">'+(dc?pct(ds/dc):'-')+'</td></tr>';
  html+='</table></div></section>';
  return html;
}
function render(data, extras){
  extras=extras||{};
  var p=data.portfolio||{},m=p.metrics||{};
  var quotes={}; (data.quotes||[]).forEach(function(q){quotes[q.code]=q});
  var lw=p.latest_weights||[], invested=0, hold='', catW={};
  (p.legs||[]).forEach(function(l,i){
    var w=lw[i]||0; invested+=w;
    if(l.category)catW[l.category]=(catW[l.category]||0)+w;
    if(w>0){
      var q=quotes[l.code], qt='';
      if(q&&q.has_iopv&&isNum(q.premium)){qt=' <span class="'+(q.premium>0.03?'gold':'muted')+'" style="font-size:11px">'+(q.premium>0.03?'高溢价 ':'溢价 ')+((q.premium>=0?'+':'')+(q.premium*100).toFixed(1))+'%</span>'}
      hold+='<div class="pfleg"><b>'+l.code+' '+(l.name||'')+'</b><span>'+qt+' '+pct(w)+'</span></div>';
    }
  });
  var cash=Math.max(0,1-invested);
  hold+='<div class="pfleg" style="border-top:1px solid var(--line-soft);margin-top:4px;padding-top:4px"><b>现金</b><span>'+pct(cash)+'</span></div>';
  var cats=Object.keys(catW).map(function(k){return k+' '+pct(catW[k])}).join(' · ');
  var pnlLine='';
  if(p.category_pnl&&Object.keys(p.category_pnl).length){pnlLine='<div class="muted" style="font-size:11px;margin-top:4px">类别累计盈亏：'+Object.keys(p.category_pnl).map(function(k){return k+' '+sgnNum(p.category_pnl[k])}).join(' · ')+'</div>'}
  var rv=rollingVol(p);
  var s='<section class="card pf"><div class="pfhead"><div class="pfname">组合</div>'+
    '<span class="pill">敞口 '+pct(p.exposure)+'</span>'+
    (isNum(p.drawdown_from_peak)?'<span class="pill">当前回撤 '+pct(p.drawdown_from_peak)+'</span>':'')+
    '<span class="pill">平均两两相关 '+num(p.correlation,3)+'</span>'+
    (p.month_total>0?'<span class="pill">月度胜率 '+num(p.month_wins/p.month_total*100,1)+'%</span>':'')+
    (isNum(rv)?'<span class="pill">滚动波动约 '+pct(rv)+'</span>':'')+'</div>'+
    '<div class="muted" style="font-size:11px">区间 '+(p.start||'')+' ~ '+(p.end||'')+'（'+(p.days||0)+' 日）· 基准 = 纳指ETF 513100 买入持有'+(cats?'　类别暴露：'+cats:'')+'</div>'+
    '<div class="tiles">'+
    tile('策略年化',pct(m.cagr),clsPct(m.cagr))+
    tile('基准年化',pct(m.bench_cagr),clsPct(m.bench_cagr))+
    tile('年化超额',pct(m.cagr-m.bench_cagr),clsPct(m.cagr-m.bench_cagr))+
    tile('最大回撤（策略/基准）',pct(m.mdd)+' / '+pct(m.bench_mdd),'muted',true)+
    tile('夏普（策略/基准）',num(m.sharpe,2)+' / '+num(m.bench_sharpe,2),'muted')+
    tile('IS 年化（2021-2023）',pct(p.is&&p.is.cagr)+' / '+pct(p.is&&p.is.bench_cagr),'muted',true)+
    tile('OOS 年化（2024-2026）',pct(p.oos&&p.oos.cagr)+' / '+pct(p.oos&&p.oos.bench_cagr),'muted',true)+
    tile('3 倍成本年化',pct(p.stress&&p.stress.cagr),'muted',true)+'</div>'+
    '<div class="pfcols"><div class="pfcol"><h4>当前持仓 '+(p.end||'')+'</h4>'+hold+pnlLine+'</div></div>';
  if(p.curve&&p.curve.dates&&p.curve.dates.length){s+='<div class="ct">分年度表现（每年起点=1，含成本）</div><div class="yeargrid" id="yeargrid"></div>'}
  if(extras.wf&&extras.wf.locked_oos){var w=extras.wf.locked_oos;
    s+='<div class="ct">滚动 Walk-forward（2021-2026 每年末重选 · 样本外拼接）</div>'+
       '<div class="tiles">'+tile('样本外年化',pct(w.cagr),'muted')+tile('最大回撤',pct(w.mdd),'muted')+tile('夏普',num(w.sharpe,2),'muted')+tile('总收益',pct(w.total),'muted')+'</div>'+
       '<div class="muted" style="font-size:11px">主组合指标即上述滚动 walk-forward 结果；全样本后见之明策略年化 '+pct(extras.wf.current_oos&&extras.wf.current_oos.cagr)+'（仅作对照，不应作为预期）。</div>';
    if(w.curve&&w.curve.dates&&w.curve.dates.length){s+='<canvas id="cv-wf" style="height:170px"></canvas>'}
  }
  s+='</section>';
  s+=renderHeatmap(p);
  var pp=data.paper||{};
  s+='<section class="card pf"><div class="pfhead"><div class="pfname">2027 纸面表现</div><span class="pill">自动记录</span></div>';
  if(pp.status==='active'){var pm=pp.metrics||{};s+='<div class="muted" style="font-size:11px">区间 '+(pp.start_date||'')+' ~ '+(pp.end_date||'')+'（'+(pp.days||0)+' 日）</div><div class="tiles">'+tile('策略年化',pct(pm.cagr),clsPct(pm.cagr))+tile('基准年化',pct(pm.bench_cagr),clsPct(pm.bench_cagr))+tile('最大回撤',pct(pm.mdd)+' / '+pct(pm.bench_mdd),'muted',true)+tile('夏普',num(pm.sharpe,2)+' / '+num(pm.bench_sharpe,2),'muted')+'</div>';}
  else{s+='<div class="muted" style="font-size:12px">'+(pp.message||'2027-01-01 起自动记录纸面表现（等待数据）')+'</div>'}
  if(pp.curve&&pp.curve.dates&&pp.curve.dates.length){s+='<div class="ct">纸面净值 vs 基准</div><canvas id="cv-paper" style="height:170px"></canvas>'}
  var led=extras.ledger;
  if(led&&led.last_date){var hist=led.history||[], last=hist.length?hist[hist.length-1]:null;
    s+='<div class="muted" style="font-size:11px;margin-top:6px">持久化模拟盘账本：'+led.last_date+' · 总资产 '+num(last&&last.equity,2)+' · 现金 '+num(led.cash,2)+'</div>';
    var trs=[];(hist||[]).forEach(function(h){(h.trades||[]).forEach(function(t){trs.push({date:h.date,code:t.code,side:t.side,shares:t.shares,price:t.price})})});
    if(trs.length){trs=trs.slice(-8).reverse();s+='<details style="margin-top:6px"><summary>最近纸面成交</summary><table><tr><th>日期</th><th>代码</th><th>方向</th><th>股数</th><th>价格</th></tr>'+trs.map(function(t){return '<tr><td>'+t.date+'</td><td>'+t.code+'</td><td>'+(t.side==='buy'?'买入':(t.side==='sell'?'卖出':'跳过买入'))+'</td><td>'+t.shares+'</td><td>'+num(t.price,3)+'</td></tr>'}).join('')+'</table></details>'}
  }
  s+='</section>';
  if(extras.history&&extras.history.length){
    var rows=extras.history.slice(-15).reverse();
    s+='<section class="card pf"><div class="pfhead"><div class="pfname">每日归档</div><span class="pill">'+extras.history.length+' 个交易日</span></div><table><tr><th>日期</th><th>年化</th><th>回撤</th><th>夏普</th><th>当前回撤</th><th>持仓</th></tr>'+
      rows.map(function(r){return '<tr><td>'+r.date+'</td><td>'+pct(r.cagr)+'</td><td>'+pct(r.mdd)+'</td><td>'+num(r.sharpe,2)+'</td><td>'+pct(r.current_drawdown)+'</td><td>'+Object.keys(r.holdings||{}).sort().join(', ')+'</td></tr>'}).join('')+'</table></section>';
  }
  document.getElementById('root').innerHTML=s;
  if(p.curve&&p.curve.dates&&p.curve.dates.length){drawYears(p)}
  if(extras.wf&&extras.wf.locked_oos&&extras.wf.locked_oos.curve&&extras.wf.locked_oos.curve.dates&&extras.wf.locked_oos.curve.dates.length){var wc=extras.wf.locked_oos.curve;drawChart('cv-wf',[{name:'样本外组合',color:'#1f4e79',data:wc.strategy},{name:'基准',color:'#b07a2a',data:wc.bench}],wc.dates,170)}
  if(pp.curve&&pp.curve.dates&&pp.curve.dates.length)drawChart('cv-paper',[{name:'纸面',color:'#1f4e79',data:pp.curve.strategy},{name:'基准',color:'#b07a2a',data:pp.curve.bench}],pp.curve.dates,170);
  var st=document.getElementById('snap-time');if(st)st.textContent='快照时间 '+(data.fetched_at||'—');
  var bd=document.getElementById('live-badge');if(bd)bd.textContent='数据快照 · 自动刷新';
}
var CACHE_KEY='quantgo_public_snapshot_v2';
var CACHE_TTL=8*60*60*1000;
function readCache(){try{var raw=localStorage.getItem(CACHE_KEY);if(!raw)return null;var o=JSON.parse(raw);if(!o||!o.data)return null;return o}catch(e){return null}}
function writeCache(d,ex){try{localStorage.setItem(CACHE_KEY,JSON.stringify({t:Date.now(),data:d,extras:ex}))}catch(e){}}
function fetchExtras(force){
  var q=force?'?t='+Date.now():'';
  var h=fetch('history.jsonl'+q,{cache:force?'no-store':'default'}).then(function(r){return r.ok?r.text():''}).catch(function(){return ''});
  var l=fetch('paper_ledger.json'+q,{cache:force?'no-store':'default'}).then(function(r){return r.ok?r.json():null}).catch(function(){return null});
  var w=fetch('walkforward.json'+q,{cache:force?'no-store':'default'}).then(function(r){return r.ok?r.json():null}).catch(function(){return null});
  return Promise.all([h,l,w]).then(function(v){
    var hist=[];(v[0]||'').trim().split('\n').forEach(function(line){if(line.trim()){try{hist.push(JSON.parse(line))}catch(e){}}});
    return {history:hist,ledger:v[1],wf:v[2]};
  });
}
function load(force){
  if(!force){
    var o=readCache();
    if(o&&Date.now()-o.t<CACHE_TTL){render(o.data,o.extras);var bg=document.getElementById('live-badge');if(bg)bg.textContent='缓存快照 · 8 小时内';return}
  }
  var btn=document.getElementById('btn-refresh');if(btn)btn.disabled=true;
  var url=force?('snapshot.json?t='+Date.now()):'snapshot.json';
  Promise.all([fetch(url,{cache:force?'no-store':'default'}).then(function(r){if(!r.ok)throw new Error('HTTP '+r.status);return r.json()}),fetchExtras(force)]).then(function(v){
    render(v[0],v[1]);writeCache(v[0],v[1]);var b=document.getElementById('btn-refresh');if(b){b.disabled=false;b.textContent='刷新'}
  }).catch(function(e){
    var o=readCache();if(o){render(o.data,o.extras);var bg=document.getElementById('live-badge');if(bg)bg.textContent='网络失败 · 使用缓存';return}
    document.getElementById('snap-time').textContent='读取失败：'+e.message;var b=document.getElementById('btn-refresh');if(b){b.disabled=false;b.textContent='重试'}
  });
}
document.getElementById('btn-refresh').addEventListener('click',function(){load(true)});
load(false);
setInterval(function(){if(!document.hidden)load(false)},30*60*1000);
