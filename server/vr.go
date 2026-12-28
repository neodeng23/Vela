package main

import (
	"database/sql"
	"html/template"
	"net/http"
	"strconv"
	"strings"
)

// VR pages are a standalone lightweight frontend served directly by Go
// (Chromium 105 compatible: no Tailwind v4, no oklch(), no backdrop-filter;
// plain CSS grid/flex + ES2020 JS) as required by 05-vr-headset-constraints.md.

type vrWork struct {
	ID        int64
	Title     string
	JavNumber string
	Year      int64
	PosterID  int64
}

type vrListData struct {
	Query    string
	Items    []vrWork
	Page     int
	PrevPage int
	NextPage int
	HasPrev  bool
	HasNext  bool
}

type vrFile struct {
	ID         int64
	Name       string
	Projection string
}

type vrDetailData struct {
	ID         int64
	Title      string
	Meta       string
	PosterID   int64
	Files      []vrFile
	Projection string
}

var vrListTmpl = template.Must(template.New("vr-list").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Vela VR</title>
<style>
body{margin:0;background:#0a0a0a;color:#f0f0f0;font-family:-apple-system,"PingFang SC","Microsoft YaHei",sans-serif}
a{color:inherit;text-decoration:none}
header{display:flex;align-items:center;gap:12px;padding:12px 16px;border-bottom:1px solid #222}
h1{font-size:18px;margin:0}
.bar{display:flex;gap:8px;padding:12px 16px}
input[type=search]{flex:1;height:40px;font-size:16px;background:#141414;color:#f0f0f0;border:1px solid #333;border-radius:6px;padding:0 12px}
button{height:40px;font-size:15px;padding:0 16px;border-radius:6px;border:1px solid #444;background:#1e1e1e;color:#f0f0f0}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(120px,1fr));gap:12px;padding:16px}
.card{display:block}
.card img{width:100%;aspect-ratio:2/3;object-fit:cover;background:#1c1c1c;display:block}
.card .ph{width:100%;aspect-ratio:2/3;background:#1c1c1c;display:flex;align-items:center;justify-content:center;color:#666;font-size:12px;padding:6px;box-sizing:border-box;text-align:center}
.card .t{font-size:13px;margin-top:6px;line-height:1.3;overflow:hidden;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical}
.pager{display:flex;gap:12px;padding:0 16px 24px;align-items:center;font-size:14px;color:#9a9a9a}
</style></head><body>
<header><h1>Vela VR</h1><a href="/" style="margin-left:auto;font-size:13px;color:#9a9a9a">主站</a></header>
<form class="bar" method="get" action="/vr"><input type="search" name="q" value="{{.Query}}" placeholder="搜索 VR 影片"><button type="submit">搜索</button></form>
<div class="grid">
{{range .Items}}
<a class="card" href="/vr/{{.ID}}">
{{if .PosterID}}<img loading="lazy" decoding="async" src="/image/{{.PosterID}}?w=480" alt="">{{else}}<div class="ph">{{.Title}}</div>{{end}}
<div class="t">{{.Title}}</div>
</a>
{{end}}
</div>
{{if not .Items}}<div style="padding:16px;color:#9a9a9a;font-size:14px">没有 VR 影片</div>{{end}}
<div class="pager">
{{if .HasPrev}}<a href="/vr?q={{.Query}}&page={{.PrevPage}}" style="color:#f0f0f0">上一页</a>{{end}}
<span>第 {{.Page}} 页</span>
{{if .HasNext}}<a href="/vr?q={{.Query}}&page={{.NextPage}}" style="color:#f0f0f0">下一页</a>{{end}}
</div>
</body></html>`))

var vrDetailTmpl = template.Must(template.New("vr-detail").Parse(`<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} - Vela VR</title>
<style>
body{margin:0;background:#0a0a0a;color:#f0f0f0;font-family:-apple-system,"PingFang SC","Microsoft YaHei",sans-serif}
a{color:#9a9a9a;text-decoration:none}
header{display:flex;align-items:center;gap:12px;padding:12px 16px;border-bottom:1px solid #222}
header .t{font-size:16px;font-weight:600;color:#f0f0f0;overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
.wrap{padding:12px 16px}
video{width:100%;max-height:72vh;background:#000;border-radius:6px;display:block}
.row{display:flex;flex-wrap:wrap;gap:8px;align-items:center;margin-top:10px}
button{height:40px;font-size:15px;padding:0 16px;border-radius:6px;border:1px solid #444;background:#1e1e1e;color:#f0f0f0}
select{height:40px;font-size:14px;background:#141414;color:#f0f0f0;border:1px solid #333;border-radius:6px;padding:0 8px;max-width:100%}
.meta{font-size:13px;color:#9a9a9a}
.note{font-size:12px;color:#777;margin-top:8px;line-height:1.5}
</style></head><body>
<header><a href="/vr">← VR 库</a><div class="t">{{.Title}}</div></header>
<div class="wrap">
<video id="player" controls playsinline preload="metadata"></video>
<div class="row">
{{if gt (len .Files) 1}}<select id="fileSel">{{range .Files}}<option value="{{.ID}}" data-projection="{{.Projection}}">{{.Name}}</option>{{end}}</select>{{end}}
<button id="enterVR">进入 VR</button>
<span id="status" class="meta">准备中…</span>
</div>
<div class="meta" style="margin-top:8px">{{.Meta}}</div>
<div class="note">「进入 VR」需要 HTTPS（装一次 CA）+ 支持 WebXR 的浏览器；不支持时退回全屏 &lt;video&gt;（Pico 浏览器自带投影）。投影：<span id="proj">{{.Projection}}</span></div>
</div>
<script>
(function(){
  var video=document.getElementById('player');
  var statusEl=document.getElementById('status');
  var enter=document.getElementById('enterVR');
  var fileSel=document.getElementById('fileSel');
  var projEl=document.getElementById('proj');
  var hls=null;
  // 播放诊断：批量 POST /api/client-log（服务端 logs/client.log），
  // 头显浏览器里看不到 devtools，卡顿/报错靠这里回传。
  var dq=[],dt=null;
  function dlog(tag,data){
    var e={t:Math.round(performance.now()),ev:tag};
    if(data){for(var k in data){if(Object.prototype.hasOwnProperty.call(data,k))e[k]=data[k];}}
    dq.push(e); if(!dt){ dt=setTimeout(function(){df(false);},2000); }
  }
  function df(beacon){
    if(dt){clearTimeout(dt);dt=null;}
    if(!dq.length){return;}
    var b=JSON.stringify({vw:window.innerWidth,vh:window.innerHeight,events:dq}); dq=[];
    if(beacon&&navigator.sendBeacon){try{if(navigator.sendBeacon('/api/client-log',new Blob([b],{type:'application/json'}))){return;}}catch(e){}}
    try{fetch('/api/client-log',{method:'POST',headers:{'Content-Type':'application/json'},body:b,keepalive:true}).catch(function(){});}catch(e){}
  }
  window.addEventListener('pagehide',function(){df(true);});
  document.addEventListener('visibilitychange',function(){if(document.visibilityState!=='visible')df(true);});
  function vstat(){
    var buf=0; try{if(video.buffered.length)buf=Math.max(0,video.buffered.end(video.buffered.length-1)-video.currentTime);}catch(e){}
    var q=null; try{if(typeof video.getVideoPlaybackQuality==='function')q=video.getVideoPlaybackQuality();}catch(e){}
    return {t:Math.round(video.currentTime*10)/10,dur:isFinite(video.duration)?Math.round(video.duration*10)/10:0,rs:video.readyState,paused:video.paused,buf:Math.round(buf*10)/10,w:video.videoWidth,h:video.videoHeight,dropped:q?q.droppedVideoFrames:0,frames:q?q.totalVideoFrames:0};
  }
  ['loadstart','loadedmetadata','canplay','playing','waiting','stalled','seeking','seeked','ended','error','pause'].forEach(function(ev){
    video.addEventListener(ev,function(){
      var s=vstat(); s.ev=ev;
      if(video.error){s.errCode=video.error.code;s.errMsg=video.error.message;}
      dlog('video',s);
    });
  });
  setInterval(function(){if(!video.paused){var s=vstat(); s.ev='hb'; dlog('hb',s);}},5000);
  function currentFile(){
    if(fileSel) return fileSel.options[fileSel.selectedIndex];
    return null;
  }
  function currentFileId(){
    var o=currentFile();
    return o?o.value:{{range $i, $f := .Files}}{{if eq $i 0}}{{$f.ID}}{{end}}{{end}};
  }
  function projection(){
    var o=currentFile();
    var p=o&&o.dataset?o.dataset.projection:{{printf "%q" .Projection}};
    return p||'flat';
  }
  function loadScript(src){return new Promise(function(res,rej){var s=document.createElement('script');s.src=src;s.onload=res;s.onerror=rej;document.head.appendChild(s);});}
  // 解码能力探测（与主站 device.ts 同口径）：canPlayType 初筛 +
  // mediaCapabilities.decodingInfo 确认（1920x1080 / 8M / 30fps）。
  var decodeProbe=null;
  function probeDecode(){
    if(decodeProbe)return decodeProbe;
    decodeProbe=new Promise(function(resolve){
      var v=document.createElement('video');
      var caps=navigator.mediaCapabilities;
      var cands=[['hevc','video/mp4; codecs="hvc1.1.6.L153.B0"'],['hevc10','video/mp4; codecs="hvc1.2.4.L153.B0"'],['hev1','video/mp4; codecs="hev1.1.6.L153.B0"']];
      var out=[],i=0;
      function next(){
        if(i>=cands.length){resolve(out.join(','));return;}
        var name=cands[i][0],type=cands[i][1];i++;
        var ok=false;try{ok=!!v.canPlayType(type);}catch(e){}
        if(!ok){next();return;}
        if(caps&&typeof caps.decodingInfo==='function'){
          caps.decodingInfo({type:'file',video:{contentType:type,width:1920,height:1080,bitrate:8000000,framerate:30}}).then(function(r){if(r&&r.supported)out.push(name);next();}).catch(next);
        }else{out.push(name);next();}
      }
      next();
    });
    return decodeProbe;
  }
  function loadPlan(id){
    statusEl.textContent='准备中…';
    probeDecode().then(function(dc){
      var q='device=headset'+(dc?'&decode='+encodeURIComponent(dc):'');
      return fetch('/api/files/'+id+'/plan?'+q).then(function(r){return r.json();});
    }).then(function(p){
      if(!p||p.error){statusEl.textContent='失败：'+(p&&p.error||'unknown');dlog('plan',{id:id,error:p&&p.error||'unknown'});return;}
      if(p.processing){setTimeout(function(){loadPlan(id);},1000);return;}
      dlog('plan',{id:id,level:p.level,protocol:p.protocol,reason:p.reason});
      statusEl.textContent='level '+p.level+' · '+p.protocol;
      projEl.textContent=projection();
      if(hls){hls.destroy();hls=null;}
      if(p.protocol==='hls'){
        loadScript('/hls.min.js').then(function(){
          if(window.Hls&&Hls.isSupported()){
            hls=new Hls();
            hls.on(Hls.Events.MANIFEST_PARSED,function(){dlog('hls',{ev2:'manifest'});});
            hls.on(Hls.Events.ERROR,function(ev,data){dlog('hls',{ev2:'error',hlsType:data.type,details:data.details,fatal:!!data.fatal,status:data.response&&data.response.code});});
            hls.loadSource(p.src);hls.attachMedia(video);
          }
          else{video.src=p.src;}
        }).catch(function(){video.src=p.src;});
      } else {
        video.src=p.src;
      }
    }).catch(function(e){statusEl.textContent='失败：'+e;});
  }
  if(fileSel){fileSel.addEventListener('change',function(){loadPlan(currentFileId());});}
  loadPlan(currentFileId());

  function fallback(){ if(video.requestFullscreen){ video.requestFullscreen().catch(function(){}); } }

  enter.addEventListener('click', function(){
    var proj=projection();
    if(!navigator.xr||!navigator.xr.isSessionSupported){fallback();return;}
    navigator.xr.isSessionSupported('immersive-vr').then(function(ok){
      if(!ok){fallback();return;}
      try{ video.play().catch(function(){}); }catch(e){}
      navigator.xr.requestSession('immersive-vr',{optionalFeatures:['local-floor']}).then(function(session){
        var XRBind=window.XRMediaBinding;
        if(!XRBind){throw new Error('no XRMediaBinding');}
        var binding=new XRBind(session);
        var layout='mono';
        if(proj==='stereo_sbs')layout='stereo-left-right';
        if(proj==='stereo_tb')layout='stereo-top-bottom';
        var layer;
        if(proj==='equirect180'||proj==='equirect360'){
          layer=binding.createEquirectLayer(video,{layout:layout});
        } else {
          layer=binding.createQuadLayer(video,{width:3.2,height:1.8,layout:layout});
        }
        return session.updateRenderState({layers:[layer]}).then(function(){
          function onFrame(t,frame){session.requestAnimationFrame(onFrame);}
          session.requestAnimationFrame(onFrame);
          session.addEventListener('end',function(){statusEl.textContent='VR 已退出';});
          statusEl.textContent='VR 播放中';
        });
      }).catch(function(e){statusEl.textContent='WebXR 不可用：'+e;fallback();});
    }).catch(function(){fallback();});
  });
})();
</script>
</body></html>`))

func (s *server) vrListWorks(r *http.Request, search string, page, limit int) ([]vrWork, int64, error) {
	base := `FROM work w WHERE EXISTS (SELECT 1 FROM media_file mf LEFT JOIN library l ON l.id = mf.library_id
	  WHERE mf.work_id = w.id AND mf.valid = 1 AND (mf.projection != 'flat' OR l.name LIKE '%vr%'))`
	var args []any
	if search != "" {
		base += ` AND (w.title LIKE ? OR COALESCE(w.jav_number,'') LIKE ?)`
		args = append(args, "%"+search+"%", "%"+search+"%")
	}
	var total int64
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) "+base, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := `SELECT w.id, w.title, COALESCE(w.jav_number,''), COALESCE(w.year,0),
	  COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0)
	  ` + base + ` ORDER BY w.id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, (page-1)*limit)
	rows, err := s.db.QueryContext(r.Context(), q, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var items []vrWork
	for rows.Next() {
		var it vrWork
		if err := rows.Scan(&it.ID, &it.Title, &it.JavNumber, &it.Year, &it.PosterID); err != nil {
			return nil, 0, err
		}
		items = append(items, it)
	}
	return items, total, rows.Err()
}

func (s *server) handleVRList(w http.ResponseWriter, r *http.Request) {
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	const limit = 60
	items, total, err := s.vrListWorks(r, search, page, limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := vrListData{
		Query: search, Items: items, Page: page,
		HasPrev: page > 1, PrevPage: page - 1,
		HasNext: int64(page*limit) < total, NextPage: page + 1,
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = vrListTmpl.Execute(w, data)
}

func (s *server) handleVRDetail(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	wk, err := s.q.GetWork(r.Context(), id)
	if err == sql.ErrNoRows {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := vrDetailData{ID: wk.ID, Title: wk.Title, Projection: "flat"}
	var javNumber string
	var year int64
	if err := s.db.QueryRowContext(r.Context(),
		`SELECT COALESCE((SELECT i.id FROM image i WHERE i.work_id = w.id AND i.kind = 'poster' ORDER BY i.id LIMIT 1), 0),
		        COALESCE(w.jav_number,''), COALESCE(w.year,0) FROM work w WHERE w.id = ?`, id).Scan(&data.PosterID, &javNumber, &year); err == nil {
		var parts []string
		if javNumber != "" {
			parts = append(parts, javNumber)
		}
		if year > 0 {
			parts = append(parts, strconv.FormatInt(year, 10))
		}
		data.Meta = strings.Join(parts, " · ")
	}
	rows, err := s.db.QueryContext(r.Context(),
		`SELECT id, file_name, projection FROM media_file WHERE work_id = ? AND valid = 1 AND file_kind = 'video' ORDER BY id`, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var f vrFile
		if err := rows.Scan(&f.ID, &f.Name, &f.Projection); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		data.Files = append(data.Files, f)
	}
	if len(data.Files) == 0 {
		http.Error(w, "no playable file", http.StatusNotFound)
		return
	}
	data.Projection = data.Files[0].Projection
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = vrDetailTmpl.Execute(w, data)
}
