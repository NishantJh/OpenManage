import { Activity, CircleCheck, Clock, RefreshCw, Router } from "lucide-react";
import type { MonitoringCheck } from "../types";
import { navigate } from "../nav";
import { Button, Card, DataTable, EmptyState, KpiTile, StatusPill, timeAgo } from "./ui";

const tone:Record<MonitoringCheck["status"],"ok"|"warn"|"bad">={online:"ok",degraded:"warn",offline:"bad",error:"bad"};

export default function MonitoringHistory({monitorHistory,onRefresh}:{monitorHistory:MonitoringCheck[];onRefresh:()=>void}){
 const checks=monitorHistory.length;
 const passed=monitorHistory.filter(c=>c.status==="online").length;
 const uptime=checks?Math.round(passed/checks*100):0;
 const devices=new Set(monitorHistory.map(c=>c.device_id)).size;
 const last=monitorHistory[0];
 return <div>
  <div className="ui-home-kpis">
   <KpiTile compact label="Uptime" value={checks?uptime+"%":"-"} icon={<CircleCheck size={16}/>} tone="green" footer={<span>{passed} of {checks} checks passed</span>}/>
   <KpiTile compact label="Checks recorded" value={checks} icon={<Activity size={16}/>} tone="blue" footer={<span>Newest first</span>}/>
   <KpiTile compact label="Devices watched" value={devices} icon={<Router size={16}/>} tone="indigo" footer={<span>{devices?"Per-device history below":"No checks yet"}</span>}/>
   <KpiTile compact label="Last check" value={last?timeAgo(last.finished_at):"-"} icon={<Clock size={16}/>} tone="violet" footer={<span>{last?last.device_name:"Waiting for the first check"}</span>}/>
  </div>
  <Card icon={<Activity size={16}/>} tone="blue" title="Monitoring history" subtitle="Persisted server-side checks, newest first." action={<Button size="sm" icon={<RefreshCw size={14}/>} onClick={onRefresh}>Refresh</Button>}>
   <DataTable rows={monitorHistory} rowKey={c=>c.id} empty={checks?undefined:<EmptyState icon={<Activity size={20}/>} tone="blue" title="No checks recorded yet. Turn on automatic checks in Settings." action={<Button onClick={()=>navigate("/preferences")}>Open Settings</Button>}/>} columns={[
    {key:"device",label:"Device",render:c=><div><b>{c.device_name}</b><small className="muted">{c.device_id}</small></div>},
    {key:"result",label:"Result",render:c=><StatusPill tone={tone[c.status]}>{c.status}</StatusPill>},
    {key:"detail",label:"Detail",render:c=>c.reason||"-"},
    {key:"finished",label:"Finished",render:c=>timeAgo(c.finished_at)},
    {key:"duration",label:"Duration",className:"num",render:c=>c.duration_ms+" ms"},
   ]}/>
  </Card>
 </div>;
}
