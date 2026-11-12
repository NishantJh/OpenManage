import { useEffect, useMemo, useState } from "react";
import { apiJSON } from "../api";
import type { Device, FirmwareHardwareQualification, FirmwarePlan, FirmwareRelease, FirmwareRollout, FirmwareRolloutQualificationStatus, Role } from "../types";
import UpgradeJob from "./UpgradeJob";
import { RefreshButton, useAutoClear } from "./ui";

const requiredChecks=[
  ["image_hash_verified","Image hash verified"],
  ["pre_flash_backup_verified","Pre-flash backup verified"],
  ["sysupgrade_test_passed","Sysupgrade test passed"],
  ["post_reboot_reachable","Device reachable after reboot"],
  ["post_reboot_inventory_verified","Post-reboot inventory verified"],
  ["management_access_verified","Management access verified"],
] as const;
const emptyPlan:FirmwarePlan={version:"",version_code:"",kernel:"",target:"",profile:"",profile_title:"",package_manager:"opkg",packages:[],kept:[],renamed:[],dropped:[],unavailable:[],removed_defaults:[],blockers:[],warnings:[]};
const activeStatuses=["awaiting_canary","canary_running","awaiting_batch","batch_running"];
const stableRelease=(r:FirmwareRelease)=>!r.snapshot&&!r.release_candidate;
const defaultRelease=(releases:FirmwareRelease[])=>releases.find(stableRelease)?.version??"";
const short=(value:string)=>value.length>18?value.slice(0,10)+"…"+value.slice(-6):value;

type QualificationDraft={
  board_name:string;model:string;source_release:string;target_release:string;tested_on:string;
  physical_hardware:boolean;upgrade_checks:string[];upgrade_outcome:string;recovery_method:string;
  recovery_outcome:string;evidence_reference:string;notes:string;
};

export default function FirmwareRollouts({devices,role,onChanged}:{devices:Device[];role:Role;onChanged:()=>void}){
  const canAdmin=role==="admin",canRead=role==="admin"||role==="operator";
  const enrolled=useMemo(()=>devices.filter(d=>d.status!=="unknown"&&d.has_key),[devices]);
  const [rollouts,setRollouts]=useState<FirmwareRollout[]>([]);
  const [selectedID,setSelectedID]=useState<number|null>(null);
  const [detail,setDetail]=useState<FirmwareRollout|null>(null);
  const [qualification,setQualification]=useState<FirmwareRolloutQualificationStatus|null>(null);
  const [releases,setReleases]=useState<FirmwareRelease[]>([]);
  const [loading,setLoading]=useState(false),[busy,setBusy]=useState(false);
  const [error,setError]=useState(""),[notice,setNotice]=useState("");
  useAutoClear(Boolean(notice),()=>setNotice(""));
  const [showCreate,setShowCreate]=useState(false);
  const [version,setVersion]=useState(""),[canaryID,setCanaryID]=useState("");
  const [assignments,setAssignments]=useState<Record<string,number>>({});
  const [maxConcurrent,setMaxConcurrent]=useState("2");
  const [pauseReason,setPauseReason]=useState("Paused by administrator");
  const [gapIndex,setGapIndex]=useState(0);
  const [qualificationDraft,setQualificationDraft]=useState<QualificationDraft>({
    board_name:"",model:"",source_release:"",target_release:"",tested_on:new Date().toISOString().slice(0,10),
    physical_hardware:false,upgrade_checks:[],upgrade_outcome:"passed",recovery_method:"failsafe",
    recovery_outcome:"passed",evidence_reference:"",notes:"",
  });

  async function loadRollouts(){
    try{
      const data=await apiJSON<FirmwareRollout[]>("/api/firmware/rollouts","GET",undefined,"Could not load update plans");
      setRollouts(data);
      setSelectedID(current=>current??data[0]?.id??null);
    }catch(e){setError(e instanceof Error?e.message:"Could not load update plans")}
  }
  async function loadDetail(id:number){
    try{
      const [campaign,qualificationStatus]=await Promise.all([
        apiJSON<FirmwareRollout>("/api/firmware/rollouts/"+id,"GET",undefined,"Could not load the update plan"),
        apiJSON<FirmwareRolloutQualificationStatus>("/api/firmware/rollouts/"+id+"/qualification-status","GET",undefined,"Could not load hardware qualification status"),
      ]);
      setDetail(campaign);setQualification(qualificationStatus);
    }catch(e){setError(e instanceof Error?e.message:"Could not load the selected update plan")}
  }
  useEffect(()=>{
    if(!canRead)return;
    setLoading(true);
    void Promise.all([
      loadRollouts(),
      apiJSON<{releases:FirmwareRelease[]}>("/api/firmware/releases","GET",undefined,"Could not load releases").then(d=>{setReleases(d.releases);setVersion(v=>v||defaultRelease(d.releases))}).catch(e=>setError(e instanceof Error?e.message:"Could not load releases")),
    ]).finally(()=>setLoading(false));
  },[canRead]);
  useEffect(()=>{if(selectedID!==null){setDetail(null);setQualification(null);void loadDetail(selectedID)}else{setDetail(null);setQualification(null)}},[selectedID]);
  useEffect(()=>{
    if(!detail||!activeStatuses.includes(detail.status))return;
    const timer=window.setInterval(()=>{void loadDetail(detail.id);void loadRollouts()},5000);
    return ()=>window.clearInterval(timer);
  },[detail?.id,detail?.status]);
  useEffect(()=>{
    const gap=qualification?.missing[gapIndex];
    if(!gap)return;
    setQualificationDraft(d=>({...d,board_name:gap.board_name,model:gap.model,source_release:gap.source_release,target_release:gap.target_release,physical_hardware:false,upgrade_checks:[],upgrade_outcome:"passed",recovery_method:"failsafe",recovery_outcome:"passed",evidence_reference:"",notes:""}));
  },[qualification?.missing,gapIndex]);

  function updateDraft<K extends keyof QualificationDraft>(key:K,value:QualificationDraft[K]){setQualificationDraft(d=>({...d,[key]:value}))}
  async function refresh(id=selectedID){
    await loadRollouts();
    if(id!==null)await loadDetail(id);
    onChanged();
  }
  async function createDraft(){
    if(!canaryID){setError("Choose which device to update first.");return}
    const selected=Object.entries(assignments).filter(([id])=>id!==canaryID);
    const highest=Math.max(0,...selected.map(([,batch])=>batch));
    const batches:string[][]=[];
    for(let batch=1;batch<=highest;batch++){
      const members=selected.filter(([,assigned])=>assigned===batch).map(([id])=>id);
      if(!members.length){setError("Batch numbers must be consecutive with no empty batches.");return}
      batches.push(members);
    }
    const body={version,canary_device_id:canaryID,batches,max_concurrent_flashes:Number(maxConcurrent)};
    setBusy(true);setError("");setNotice("");
    try{
      const created=await apiJSON<FirmwareRollout>("/api/firmware/rollouts","POST",body,"Could not create the update plan");
      setSelectedID(created.id);setDetail(created);setShowCreate(false);setAssignments({});
      try{
        await apiJSON<FirmwareRollout>("/api/firmware/rollouts/"+created.id+"/preview","POST",undefined,"Could not check the plan");
        await loadDetail(created.id);setNotice("Plan created and checked. Look it over before you start.");
      }catch(e){setError(e instanceof Error?e.message:"Could not check the plan");await loadDetail(created.id)}
      await loadRollouts();onChanged();
    }catch(e){setError(e instanceof Error?e.message:"Could not create the update plan")}
    finally{setBusy(false)}
  }
  async function action(path:string,body?:unknown,success?:string){
    if(!detail)return;
    setBusy(true);setError("");setNotice("");
    try{
      await apiJSON("/api/firmware/rollouts/"+detail.id+path,"POST",body,"Update plan action failed");
      await refresh(detail.id);
      if(success)setNotice(success);
    }catch(e){setError(e instanceof Error?e.message:"Update plan action failed");await loadDetail(detail.id)}
    finally{setBusy(false)}
  }
  async function prepareDevice(deviceID:string){
    if(!detail)return;
    setBusy(true);setError("");setNotice("");
    try{
      await apiJSON("/api/firmware/rollouts/"+detail.id+"/devices/"+deviceID+"/prepare","POST",undefined,"Could not get the device ready");
      await refresh(detail.id);setNotice("Device preparation started. The existing upgrade job will show progress and the individual flash confirmation.");
    }catch(e){setError(e instanceof Error?e.message:"Could not get the device ready");await loadDetail(detail.id)}
    finally{setBusy(false)}
  }
  async function recordQualification(){
    if(!detail||!qualificationDraft.evidence_reference.trim()){setError("Say where the proof is.");return}
    setBusy(true);setError("");setNotice("");
    try{
      await apiJSON<FirmwareHardwareQualification>("/api/firmware/hardware-qualifications","POST",qualificationDraft,"Could not save the test record");
      await loadDetail(detail.id);onChanged();setNotice("Test record saved.");
    }catch(e){setError(e instanceof Error?e.message:"Could not save the test record")}
    finally{setBusy(false)}
  }
  const selected=detail;
  const canStart=Boolean(canAdmin&&selected?.status==="previewed"&&qualification?.qualified);
  const canAdvance=Boolean(canAdmin&&selected?.status==="awaiting_batch");
  const canPause=Boolean(canAdmin&&selected&&activeStatuses.includes(selected.status));
  const canResume=Boolean(canAdmin&&selected?.status==="paused");
  const canCancel=Boolean(canAdmin&&selected&&!selected.devices.some(d=>d.upgrade_id||(d.requeued_count??0)>0)&&selected.status!=="complete"&&selected.status!=="cancelled");
  const canPreview=Boolean(canAdmin&&selected?.status==="draft");
  const currentBatchLabel=selected?.current_batch===0?"First device":"Group "+(selected?.current_batch??0);

  if(!canRead)return null;
  return <section className="firmware-rollouts">
    <div className="section-head"><div><h2>Update several devices</h2><p>Update one device first. If it works, update the rest in small groups. Nothing starts until you say so.</p></div><div className="tools">{canAdmin&&<button className="primary" onClick={()=>setShowCreate(v=>!v)}>{showCreate?"Close":"New update plan"}</button>}<RefreshButton onRefresh={()=>refresh()} disabled={loading||busy} /></div></div>
    {error&&<div className="error backup-message">{error}</div>}
    {notice&&<div className="notice backup-message">{notice}</div>}
    {showCreate&&canAdmin&&<div className="table-card rollout-create">
      <div className="table-meta"><span>● &nbsp; New update plan</span><span>Making a plan does not change any device.</span></div>
      <div className="rollout-form-grid">
        <label>Target release<select className="secondary" value={version} onChange={e=>setVersion(e.target.value)}>{releases.filter(stableRelease).map(r=><option key={r.version} value={r.version}>{r.version} · {r.branch}</option>)}</select></label>
        <label>Update this device first<select className="secondary" value={canaryID} onChange={e=>setCanaryID(e.target.value)}><option value="">Choose a device</option>{enrolled.map(d=><option key={d.id} value={d.id}>{d.name} · {d.firmware||"release unknown"}</option>)}</select></label>
        <label>Devices updated at the same time<select className="secondary" value={maxConcurrent} onChange={e=>setMaxConcurrent(e.target.value)}><option value="1">1 device</option><option value="2">2 devices (maximum)</option></select></label>
      </div>
      <p className="firmware-read">Tick the other devices and put them in groups. The first device is updated alone, before any group.</p>
      <div className="rollout-device-select">
        {enrolled.filter(d=>d.id!==canaryID).map(d=><div className="rollout-device-row" key={d.id}>
          <label><input type="checkbox" checked={assignments[d.id]!==undefined} onChange={e=>setAssignments(old=>{const next={...old};if(e.target.checked)next[d.id]=1;else delete next[d.id];return next})}/><span><b>{d.name}</b><small>{d.model||"Model unknown"} · {d.firmware||"Release unknown"} · {d.status}</small></span></label>
          {assignments[d.id]!==undefined&&<select className="secondary" aria-label={"Batch for "+d.name} value={assignments[d.id]} onChange={e=>setAssignments(old=>({...old,[d.id]:Number(e.target.value)}))}>{[1,2,3,4].map(n=><option key={n} value={n}>Batch {n}</option>)}</select>}
        </div>)}
        {!enrolled.length&&<p className="empty-line">Add devices before making an update plan.</p>}
      </div>
      <div className="snapshot-controls"><button className="primary" disabled={busy||!version||!canaryID||!enrolled.length} onClick={()=>void createDraft()}>{busy?"Creating…":"Create plan"}</button></div>
    </div>}
    <div className="rollout-layout">
      <div className="table-card rollout-list">
        <div className="table-meta"><span>● &nbsp; Update plans &nbsp; <b>{rollouts.length}</b></span></div>
        {loading?<p className="empty-line">Loading update plans…</p>:rollouts.length===0?<p className="empty-line">No update plans yet.</p>:rollouts.map(r=><button key={r.id} className={"rollout-list-item"+(selectedID===r.id?" selected":"")} onClick={()=>setSelectedID(r.id)}>
          <span><b>#{r.id} · OpenWrt {r.version}</b><small>{r.devices.length} devices · {r.created_at?new Date(r.created_at).toLocaleDateString():""}</small></span><strong className={"rollout-status status-"+r.status}>{r.status.replaceAll("_"," ")}</strong>
        </button>)}
      </div>
      <div className="rollout-detail">
        {!selected&&<div className="table-card"><p className="empty-line">Choose an update plan or make a new one.</p></div>}
        {selected&&<>
          <div className="table-card rollout-overview">
            <div className="table-meta"><span>● &nbsp; Update plan #{selected.id} · OpenWrt {selected.version}</span><strong className={"rollout-status status-"+selected.status}>{selected.status.replaceAll("_"," ")}</strong></div>
            <div className="rollout-facts"><div><small>CURRENT STEP</small><b>{currentBatchLabel}</b></div><div><small>AT THE SAME TIME</small><b>up to {selected.max_concurrent_flashes}</b></div><div><small>DEVICES</small><b>{selected.devices.length}</b></div><div><small>UPDATED FIRST</small><b>{selected.devices.find(d=>d.device_id===selected.canary_device_id)?.device_name??selected.canary_device_id}</b></div></div>
            {selected.pause_reason&&<div className="warning backup-message"><b>Paused:</b> {selected.pause_reason}<p>Do not retry a flash that may have been sent. Look at the device notes below. Resume works only when no device may have been changed; a device whose update never started goes back to the queue.</p></div>}
            <div className="snapshot-controls">
              {canPreview&&<button className="primary" disabled={busy} onClick={()=>void action("/preview",undefined,"Plan checked.")}>Check plan</button>}
              {canStart&&<button className="primary danger" disabled={busy} onClick={()=>void action("/start",undefined,"Plan started. Get the first device ready.")}>Start plan</button>}
              {canAdvance&&<button className="primary" disabled={busy} onClick={()=>void action("/advance",undefined,"Next group is ready.")}>Continue with next group</button>}
              {canPause&&<button className="secondary" disabled={busy} onClick={()=>void action("/pause",{reason:pauseReason})}>Pause plan</button>}
              {canResume&&<button className="primary" disabled={busy} onClick={()=>void action("/resume",undefined,"Plan resumed.")}>Resume plan</button>}
              {canCancel&&<button className="secondary" disabled={busy} onClick={()=>void action("/cancel",undefined,"Plan cancelled. No device was changed.")}>Cancel plan</button>}
            </div>
            {canPause&&<label className="rollout-pause-reason">Pause reason<input value={pauseReason} maxLength={500} onChange={e=>setPauseReason(e.target.value)}/></label>}
            {selected.status==="previewed"&&qualification&&!qualification.qualified&&<p className="empty-line">This plan cannot start until each kind of device has been tried on this hardware.</p>}
          </div>
          {selected.status!=="draft"&&<div className="table-card rollout-qualification">
            <div className="table-meta"><span>● &nbsp; Tried on this hardware</span><b>{qualification?.qualified?"TRIED":"NOT YET TRIED"}</b></div>
            {qualification&&<p>{qualification.matched.length} of {qualification.required_hardware} kinds of device already tried.</p>}
            {qualification?.matched.map(q=><div className="rollout-qualification-row" key={q.id}><b>{q.board_name} · {q.model}</b><span>{q.source_release} → {q.target_release}</span><small>Tested {q.tested_on} · recovery: {q.recovery_method} · evidence: {q.evidence_reference}</small></div>)}
            {qualification?.missing.map((gap,i)=><div className="rollout-qualification-row missing" key={gap.board_name+"|"+gap.model+"|"+gap.source_release}>
              <b>Not tried yet · {gap.board_name} · {gap.model}</b><span>{gap.source_release} → {gap.target_release}</span><small>{gap.device_ids.length} device(s): {gap.device_ids.map(id=>selected.devices.find(d=>d.device_id===id)?.device_name??short(id)).join(", ")}</small>
              {canAdmin&&<button className="secondary" onClick={()=>setGapIndex(i)}>Mark as tested</button>}
            </div>)}
            {canAdmin&&qualification?.missing[gapIndex]&&<div className="rollout-qualification-form">
              <h3>Mark as tested</h3>
              <p>Only record a test you really did on this exact device. The record cannot be edited later and needs a note of where the proof is.</p>
              <div className="rollout-form-grid">
                <label>Board<input value={qualificationDraft.board_name} readOnly/></label>
                <label>Model<input value={qualificationDraft.model} readOnly/></label>
                <label>Source release<input value={qualificationDraft.source_release} readOnly/></label>
                <label>Target release<input value={qualificationDraft.target_release} readOnly/></label>
                <label>Tested on<input type="date" value={qualificationDraft.tested_on} onChange={e=>updateDraft("tested_on",e.target.value)}/></label>
                <label>Upgrade outcome<select className="secondary" value={qualificationDraft.upgrade_outcome} onChange={e=>updateDraft("upgrade_outcome",e.target.value)}><option value="passed">Passed</option><option value="failed">Failed</option></select></label>
                <label>Recovery method<select className="secondary" value={qualificationDraft.recovery_method} onChange={e=>updateDraft("recovery_method",e.target.value)}><option value="failsafe">Failsafe</option><option value="factory_reset">Factory reset</option><option value="serial_console">Serial console</option><option value="tftp">TFTP</option><option value="dual_image">Dual image</option><option value="not_exercised">Not exercised</option></select></label>
                <label>Recovery outcome<select className="secondary" value={qualificationDraft.recovery_outcome} onChange={e=>updateDraft("recovery_outcome",e.target.value)}><option value="passed">Passed</option><option value="failed">Failed</option></select></label>
              </div>
              <label className="check-row"><input type="checkbox" checked={qualificationDraft.physical_hardware} onChange={e=>updateDraft("physical_hardware",e.target.checked)}/> I tested this exact board/model on physical hardware.</label>
              <div className="rollout-checks"><b>Required upgrade checks</b>{requiredChecks.map(([key,label])=><label className="check-row" key={key}><input type="checkbox" checked={qualificationDraft.upgrade_checks.includes(key)} onChange={e=>updateDraft("upgrade_checks",e.target.checked?[...qualificationDraft.upgrade_checks,key]:qualificationDraft.upgrade_checks.filter(x=>x!==key))}/>{label}</label>)}</div>
              <label>Where is the proof?<input value={qualificationDraft.evidence_reference} onChange={e=>updateDraft("evidence_reference",e.target.value)} placeholder="Lab run, ticket, report or test record"/></label>
              <label>Notes<textarea value={qualificationDraft.notes} onChange={e=>updateDraft("notes",e.target.value)} rows={2}/></label>
              <div className="snapshot-controls"><button className="primary" disabled={busy||!qualificationDraft.evidence_reference.trim()} onClick={()=>void recordQualification()}>Save test record</button></div>
            </div>}
          </div>}
          <div className="table-card rollout-members">
            <div className="table-meta"><span>● &nbsp; Order of devices</span><span>Now: {currentBatchLabel}</span></div>
            {selected.devices.map(member=><article className={"rollout-member"+(member.batch_number===selected.current_batch?" current":"")} key={member.device_id}>
              <div className="rollout-member-head">
                <div><b>{member.device_name}</b><small>{member.model} · {member.current_release} → {selected.version} · {member.board_name} / {member.target}</small></div>
                <div><span className="rollout-batch">{member.batch_number===0?"FIRST":"GROUP "+member.batch_number}</span><strong className={"rollout-status status-"+member.status}>{member.status.replaceAll("_"," ")}</strong></div>
              </div>
              {member.plan&&<div className="rollout-plan-summary"><span>Plan fingerprint <code>{short(member.plan_digest??"")}</code></span><span>Inventory <code>{short(member.inventory_digest)}</code></span><span>Package list version <b>{member.desired_package_set_revision}</b></span><span>{member.plan.packages.length} package entries · {member.plan.warnings.length} warnings · {member.plan.blockers.length} blockers</span></div>}
              {member.guidance&&<p className="warning"><b>What to do:</b> {member.guidance}</p>}
              {member.plan?.blockers.map(item=><p className="error" key={item}>{item}</p>)}
              {member.plan?.warnings.map(item=><p className="warning" key={item}>{item}</p>)}
              {canAdmin&&member.status==="queued"&&member.batch_number===selected.current_batch&&((member.batch_number===0&&selected.status==="awaiting_canary")||(member.batch_number>0&&selected.status==="batch_running"))&&<div className="snapshot-controls"><button className="secondary" disabled={busy} onClick={()=>void prepareDevice(member.device_id)}>Get {member.device_name} ready</button></div>}
              {member.upgrade_id!==undefined&&member.upgrade_id!==null&&<UpgradeJob deviceId={member.device_id} deviceName={member.device_name} version={selected.version} role={role} plan={member.plan??emptyPlan} campaignMode upgradeId={member.upgrade_id} campaignActive={activeStatuses.includes(selected.status)}/>}
            </article>)}
          </div>
        </>}
      </div>
    </div>
  </section>;
}
