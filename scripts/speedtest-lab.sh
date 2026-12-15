#!/usr/bin/env bash
# Virtual lab for the SQM speed test: a rate-limited network namespace plus a delay proxy.
# Needs root, iproute2 (tc tbf) and Go. Usage: scripts/speedtest-lab.sh [rate] [one-way-delay]
set -euo pipefail
RATE=${1:-200mbit}; DELAY=${2:-25ms}
tmp=$(mktemp -d); trap 'kill $(jobs -p) 2>/dev/null; ip netns del omsrv 2>/dev/null; ip link del omc 2>/dev/null; rm -rf "$tmp"' EXIT
cat >"$tmp/srv.go" <<'GO'
package main
import ("net/http";"io";"strconv";"log")
func main(){buf:=make([]byte,2<<20)
http.HandleFunc("/down",func(w http.ResponseWriter,r *http.Request){n,_:=strconv.ParseInt(r.URL.Query().Get("bytes"),10,64);w.Header().Set("Content-Length",strconv.FormatInt(n,10));for n>0{c:=int64(len(buf));if n<c{c=n};w.Write(buf[:c]);n-=c}})
http.HandleFunc("/small",func(w http.ResponseWriter,r *http.Request){w.Header().Set("Content-Length","1250000");w.Write(buf[:1250000])})
http.HandleFunc("/up",func(w http.ResponseWriter,r *http.Request){io.Copy(io.Discard,r.Body)})
log.Fatal(http.ListenAndServe("10.77.0.2:8080",nil))}
GO
cat >"$tmp/proxy.go" <<'GO'
package main
import ("net";"time";"os";"log")
type chunk struct{b []byte;at time.Time}
func pipe(dst,src net.Conn,d time.Duration){q:=make(chan chunk,100000)
go func(){for c:=range q{time.Sleep(time.Until(c.at));dst.Write(c.b)};dst.Close()}()
buf:=make([]byte,64<<10)
for{n,err:=src.Read(buf);if n>0{q<-chunk{append([]byte(nil),buf[:n]...),time.Now().Add(d)}};if err!=nil{break}};close(q)}
func main(){d,_:=time.ParseDuration(os.Args[3]);l,err:=net.Listen("tcp",os.Args[1]);if err!=nil{log.Fatal(err)}
for{c,_:=l.Accept();go func(){s,err:=net.Dial("tcp",os.Args[2]);if err!=nil{c.Close();return};go pipe(s,c,d);pipe(c,s,d)}()}}
GO
(cd "$tmp" && go build -o srv srv.go && go build -o proxy proxy.go)
ip netns add omsrv
ip link add omc type veth peer name oms; ip link set oms netns omsrv
ip addr add 10.77.0.1/24 dev omc; ip link set omc up
ip netns exec omsrv ip addr add 10.77.0.2/24 dev oms
ip netns exec omsrv ip link set oms up; ip netns exec omsrv ip link set lo up
tc qdisc add dev omc root tbf rate "$RATE" burst 256k latency 20ms
ip netns exec omsrv tc qdisc add dev oms root tbf rate "$RATE" burst 256k latency 20ms
ip netns exec omsrv "$tmp/srv" & "$tmp/proxy" 127.0.0.1:8081 10.77.0.2:8080 "$DELAY" &
sleep 1
OM_SPEED_LAB_URL=http://127.0.0.1:8081 go test ./cmd/openmanage -run TestSpeedLab -v -count=1
