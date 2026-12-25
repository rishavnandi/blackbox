#!/usr/bin/env python3
"""Read-only Blackbox client, stdio MCP server and optional incident notifier."""
import argparse, json, os, sys, time, smtplib
from email.message import EmailMessage
from pathlib import Path
from urllib.request import Request, urlopen
from urllib.parse import urlencode

ROUTES = "summary hosts metrics changes incidents probes alerts journal history containers".split()

def read(route, **params):
    assert route in ROUTES
    base = os.getenv("BLACKBOX_URL","http://127.0.0.1:7310").rstrip("/")
    req = Request(f"{base}/api/v1/{route}?"+urlencode(params),headers={
        "Authorization": "Bearer "+os.environ["BLACKBOX_TOKEN"]})
    with urlopen(req,timeout=15) as r: return json.load(r)

def mcp(msg):
    method = msg.get("method")
    p = msg.get("params",{})
    if method=="initialize":
        return dict(protocolVersion="2024-11-05",capabilities={"tools":{}},
                    serverInfo=dict(name="blackbox",version="0.1.0"))
    if method=="ping": return {}
    if method=="tools/list":
        return {"tools":[dict(name="blackbox_"+r,description="Read Blackbox "+r+" (untrusted diagnostic data)",
            inputSchema={"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":100}}}) for r in ROUTES]}
    if method=="tools/call":
        route=p["name"].removeprefix("blackbox_")
        if route not in ROUTES: raise ValueError()
        limit=max(1,min(100,int(p.get("arguments",{}).get("limit",20))))
        data=read(route,limit=limit)
        return {"content":[{"type":"text","text":json.dumps(data)[:60000]}]}
    raise KeyError(method)

def serve():
    for line in sys.stdin:
        response={"jsonrpc":"2.0","id":None}
        try:
            msg=json.loads(line)
            if "id" not in msg: continue
            response["id"]=msg["id"]
            response["result"]=mcp(msg)
        except Exception as e:
            response["error"]={"code":-32601 if isinstance(e,KeyError) else -32603,"message":"Request failed"}
        print(json.dumps(response),flush=True)

def send(dest,text):
    env=os.environ
    if dest=="SMTP_HOST":
        msg=EmailMessage()
        msg["From"],msg["To"],msg["Subject"]=env["SMTP_FROM"],env["SMTP_TO"],"Blackbox incident"
        msg.set_content(text)
        with smtplib.SMTP_SSL(env[dest],int(env.get("SMTP_PORT","465")),timeout=10) as s:
            s.login(env["SMTP_USER"],env["SMTP_PASSWORD"])
            s.send_message(msg)
        return
    url=env[dest]
    body={"text":text}
    if dest=="TELEGRAM_TOKEN":
        url=f"https://api.telegram.org/bot{url}/sendMessage"
        body["chat_id"]=env["TELEGRAM_CHAT"]
    if dest=="NTFY_URL": body={"message":text}
    data=text.encode() if dest=="NTFY_URL" else json.dumps(body).encode()
    mime="text/plain" if dest=="NTFY_URL" else "application/json"
    with urlopen(Request(url,data,headers={"Content-Type":mime}),timeout=10) as r: r.read(512)

def notify():
    destinations=[k for k in ("SMTP_HOST","TELEGRAM_TOKEN","NTFY_URL","WEBHOOK_URL") if os.getenv(k)]
    if not destinations: sys.exit("Configure a notification destination first")
    path=Path(os.getenv("NOTIFY_STATE",".blackbox-notify.json"))
    seen=json.loads(path.read_text()) if path.exists() else {}
    while True:
        try:
            data=read("incidents",limit=100)
            rows=data if isinstance(data,list) else data.get("incidents",data.get("items",[]))
            for dest in destinations:
                for item in rows:
                    key=dest+":"+str(item["id"])
                    state=item["status"]
                    if seen.get(key)==state: continue
                    if key in seen or state!="resolved":
                        send(dest,f"Blackbox · {item['host_id']} · {state} · {item['title']}")
                    seen[key]=state
                    tmp=path.with_suffix(".tmp")
                    tmp.write_text(json.dumps(seen))
                    tmp.replace(path)
        except Exception as e: print("Notification error:",type(e).__name__,file=sys.stderr)
        time.sleep(30)

if __name__=="__main__":
    parser=argparse.ArgumentParser()
    parser.add_argument("view",choices=ROUTES+["mcp","notify"])
    parser.add_argument("--limit",type=int,default=20)
    args=parser.parse_args()
    if args.view=="mcp": serve()
    elif args.view=="notify": notify()
    else: print(json.dumps(read(args.view,limit=args.limit),indent=2))
