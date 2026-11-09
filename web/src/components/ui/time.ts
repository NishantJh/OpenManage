// Relative time for tables, feeds and cards. Full date stays available for tooltips.
export function timeAgo(iso:string, now=Date.now()):string{
  const t=new Date(iso).getTime();
  if(!Number.isFinite(t))return "never";
  const s=Math.max(0,Math.floor((now-t)/1000));
  if(s<60)return "just now";
  if(s<3600)return Math.floor(s/60)+" min ago";
  if(s<86400)return Math.floor(s/3600)+" h ago";
  return Math.floor(s/86400)+" d ago";
}
export function fullTime(iso:string):string{
  const t=new Date(iso).getTime();
  return Number.isFinite(t)?new Date(t).toLocaleString():"Never";
}
