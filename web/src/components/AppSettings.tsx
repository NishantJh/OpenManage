import { Bell, Plug, SlidersHorizontal } from "lucide-react";
import { navigate } from "../nav";
import type { Role } from "../types";
import { Button, Card } from "./ui";

// Interim Settings page: the shell has one home for app settings (D7), and the
// Settings slice fills it. Until then it points at where each setting lives today.
export default function AppSettings({role}:{role:Role}){
 return <div>
  {role!=="admin"?<div className="notice">Only administrators can change app settings.</div>:<div className="settings-links">
   <Card icon={<SlidersHorizontal size={18}/>} title="Schedules" subtitle="Checks, snapshots and backups" tone="blue">
    <p>Automatic checks and the backup and snapshot schedules still live on their current pages.</p>
    <div className="ui-inline-actions"><Button onClick={()=>navigate("/monitoring")}>Checks</Button><Button onClick={()=>navigate("/backups")}>Backups</Button></div>
   </Card>
   <Card icon={<Bell size={18}/>} title="Notifications" subtitle="Device alerts and chat destinations" tone="amber">
    <p>Device alerts and the Telegram or Discord destinations are under Wi-Fi &gt; Guests.</p>
    <div className="ui-inline-actions"><Button onClick={()=>navigate("/configuration")}>Open Wi-Fi</Button></div>
   </Card>
   <Card icon={<Plug size={18}/>} title="Time and integrations" subtitle="NTP, timezone and Home Assistant" tone="violet">
    <p>Fleet time and NTP and the Home Assistant connection are under Wi-Fi &gt; Advanced.</p>
    <div className="ui-inline-actions"><Button onClick={()=>navigate("/configuration")}>Open Wi-Fi</Button></div>
   </Card>
  </div>}
 </div>;
}
