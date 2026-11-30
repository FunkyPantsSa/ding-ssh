package webserver

import "net/http"

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	if s.authenticate(r) != nil {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(loginHTML))
}

const loginHTML = `<!doctype html>
<html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>登录 · ding-ssh</title>
<style>html{color-scheme:dark;font:16px system-ui,sans-serif;background:#111820;color:#edf2f7}body{min-height:100vh;margin:0;display:grid;place-items:center}main{box-sizing:border-box;width:min(420px,90vw);padding:32px;border:1px solid #364153;border-radius:20px;background:#1b2530}h1{font-size:24px;margin-top:0}p{color:#b1becb;line-height:1.6}label{display:block;margin:24px 0 8px}input,button{box-sizing:border-box;width:100%;padding:12px;border-radius:8px;font:inherit}input{background:#111820;border:1px solid #526274;color:inherit}button{margin-top:20px;background:#a7d9f5;border:0;color:#123047;font-weight:600;cursor:pointer}button:disabled{opacity:.6}#error{color:#ffb4ab;min-height:24px}</style></head>
<body><main><h1>ding-ssh</h1><p>登录服务器工作区</p><form id="login"><label for="password">管理员密码</label><input id="password" type="password" name="password" autocomplete="current-password" required autofocus maxlength="1024"><p id="error" role="alert"></p><button type="submit">登录</button></form></main>
<script>document.getElementById('login').addEventListener('submit',async function(event){event.preventDefault();var button=this.querySelector('button');var error=document.getElementById('error');button.disabled=true;error.textContent='';try{var response=await fetch('/api/auth/login',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({password:document.getElementById('password').value}),credentials:'same-origin'});if(response.ok){location.replace('/');return}error.textContent=response.status===429?'登录尝试过多，请稍后重试。':response.status===401?'密码不正确。':'登录失败，请稍后重试。'}catch(e){error.textContent='无法连接服务器，请检查网络。'}finally{button.disabled=false}})</script></body></html>`
