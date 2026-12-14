import { formatCents, moneyJSON, bounds, roundedRatio } from "./money";
import { useEffect, useState } from "react";

type Row = Record<string, string | number | bigint>;
type Overview = { revenue: bigint; orders: number; pendingOrders: number; users: number; sellers: number; products: number; pendingRefunds: number; pendingProducts: number; revenueSeries: { date: string; revenue: bigint }[]; recentOrders: Row[]; recentUsers: Row[]; topProducts: Row[]; latestActivity: Row[] };
type JobStats = { processed: number; pending: number; running: number; failed: number; averageProcessingMs: number; recentCompleted: Row[] };

const sections = [
  ["overview", "Overview", "◫"], ["users", "Users", "♙"], ["sellers", "Sellers", "♧"],
  ["products", "Products", "▦"], ["orders", "Orders", "▤"], ["refunds", "Refunds", "↩"],
  ["tickets", "Support tickets", "◉"], ["jobs", "Background jobs", "↻"], ["activity", "Audit log", "≡"],
];

function money(value: unknown, currency = "EUR") { return typeof value === "bigint" ? formatCents(value, currency, "en") : "—"; }
function date(value: unknown) { return value ? new Date(String(value)).toLocaleString() : "—"; }

export default function AdminDashboard() {
  const section = new URLSearchParams(location.search).get("view") || "overview";
  const [overview, setOverview] = useState<Overview | null>(null);
  const [rows, setRows] = useState<Row[]>([]);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState("");
  const [jobType, setJobType] = useState("");
  const [range, setRange] = useState("daily");
  const [offset, setOffset] = useState(0);
  const [hasMore, setHasMore] = useState(false);
  const [busy, setBusy] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [jobStats, setJobStats] = useState<JobStats | null>(null);
  const [jobDetails, setJobDetails] = useState<{ job: Row; history: Row[] } | null>(null);

  async function load(search = query, selected = filter, pageOffset = offset) {
    setBusy(true); setError("");
    try {
      if (section === "overview") {
        const response = await fetch(`/api/admin/overview?range=${range}`); const data = await moneyJSON(response);
        if (!response.ok) throw new Error(data.error || "Could not load overview"); setOverview(data);
      } else if (section === "jobs") {
        const params = new URLSearchParams({ q: search, limit: "25", offset: String(pageOffset), status: selected, type: jobType });
        const [response, statsResponse] = await Promise.all([fetch(`/api/admin/jobs?${params}`), fetch("/api/admin/jobs/statistics")]);
        const [data, stats] = await Promise.all([response.json(), statsResponse.json()]);
        if (!response.ok || !statsResponse.ok) throw new Error(data.error || stats.error || "Could not load background jobs");
        setRows(data); setJobStats(stats); setHasMore(data.length === 25);
      } else {
        const endpoint = section === "sellers" ? "users" : section;
        const params = new URLSearchParams({ q: search, limit: "25", offset: String(pageOffset) });
        if (section === "users" && selected) params.set("role", selected);
        if (section === "sellers") params.set("role", "key_seller");
        if (section === "products" && selected) params.set("status", selected);
        const response = await fetch(`/api/admin/${endpoint}?${params}`); const data = await moneyJSON(response);
        if (!response.ok) throw new Error(data.error || "Could not load records"); setRows(data); setHasMore(data.length === 25);
      }
    } catch (reason) { setError(reason instanceof Error ? reason.message : "Could not load this section"); }
    finally { setBusy(false); }
  }
  useEffect(() => { void load("", ""); }, [section, range]);

  async function mutate(url: string, method: string, body: Row, confirmText?: string) {
    if (confirmText && !window.confirm(confirmText)) return;
    setNotice(""); setError("");
    try { const response = await fetch(url, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }); const data = await response.json(); if (!response.ok) throw new Error(data.error || "Could not save change"); setNotice("Saved successfully."); await load(); }
    catch (reason) { setError(reason instanceof Error ? reason.message : "Could not save change"); }
  }

  async function inspectJob(id: number) {
    setError("");
    try { const response = await fetch(`/api/admin/jobs/${id}`); const data = await response.json(); if (!response.ok) throw new Error(data.error || "Could not load job details"); setJobDetails(data); }
    catch (reason) { setError(reason instanceof Error ? reason.message : "Could not load job details"); }
  }

  const currentLabel = sections.find(([id]) => id === section)?.[1] || "Overview";
  const columns: Record<string, [string, string][]> = {
    users: [["id","ID"],["email","Email"],["role","Role"],["status","Status"],["orderCount","Orders"],["createdAt","Joined"]],
    sellers: [["id","ID"],["email","Seller"],["status","Account"],["orderCount","Orders"],["createdAt","Joined"]],
    products: [["name","Product"],["seller","Seller"],["platform","Platform"],["region","Region"],["price","Price"],["status","Review"]],
    orders: [["id","Order ID"],["customer","Customer"],["items","Items"],["total","Total"],["paymentStatus","Payment"],["status","Status"],["createdAt","Date"]],
    refunds: [["id","Request"],["orderId","Order"],["customer","Customer"],["reason","Reason"],["status","Status"],["createdAt","Date"]],
    activity: [["admin","Admin"],["action","Action"],["entity","Record"],["entityId","ID"],["details","Details"],["createdAt","Date"]],
    jobs: [["id","ID"],["type","Job type"],["status","Status"],["attemptCount","Attempts"],["priority","Priority"],["createdAt","Created"],["lastError","Last error"]],
  };

  return <main className="admin-shell page-width">
    <aside className="admin-sidebar"><div className="admin-brand"><span className="admin-brand-mark">E</span><span>ENEBA<small>ADMIN CONSOLE</small></span></div><nav>{sections.map(([id,label,icon]) => <a className={id===section?"active":""} key={id} href={id==="tickets"?"/admin/tickets":`/admin?view=${id}`}><span>{icon}</span>{label}{id==="tickets"&&<small>↗</small>}</a>)}</nav><a className="admin-back" href="/">← Back to store</a></aside>
    <section className="admin-content"><header className="admin-topbar"><div><span>ADMINISTRATION / {currentLabel.toUpperCase()}</span><h1>{section === "overview" ? "Marketplace overview" : currentLabel}</h1></div><span className="admin-live"><i/> Live data</span></header>
      {notice && <p className="seller-notice admin-notice">{notice}</p>}{error && <div className="catalog-message catalog-message--error">{error}</div>}
      {section === "overview" && overview && <>
        <div className="admin-stat-grid">{[["Revenue",money(overview.revenue),"↗"],["Orders",overview.orders,"▤"],["Pending orders",overview.pendingOrders,"◷"],["Registered users",overview.users,"♙"],["Active sellers",overview.sellers,"♧"],["Products listed",overview.products,"▦"],["Pending refunds",overview.pendingRefunds,"↩"],["Awaiting approval",overview.pendingProducts,"◷"]].map(([label,value,icon])=><article className="admin-stat" key={String(label)}><span>{icon}</span><small>{label}</small><strong>{value}</strong></article>)}</div>
        <article className="admin-panel admin-chart"><header><div><h2>Revenue</h2><p>{range === "daily" ? "Last 7 days" : range === "weekly" ? "Last 12 weeks" : "Last 12 months"} · EUR</p></div><select aria-label="Revenue chart range" value={range} onChange={event=>setRange(event.target.value)}><option value="daily">Daily</option><option value="weekly">Weekly</option><option value="monthly">Monthly</option></select></header><svg viewBox="0 0 700 180" preserveAspectRatio="none" role="img" aria-label={`${range} revenue chart`}><defs><linearGradient id="revenueFill" x1="0" x2="0" y1="0" y2="1"><stop offset="0" stopColor="#b5f23d" stopOpacity=".3"/><stop offset="1" stopColor="#b5f23d" stopOpacity="0"/></linearGradient></defs>{overview.revenueSeries.length>1&&(()=>{const {max}=bounds(overview.revenueSeries.map(p=>p.revenue));const pts=overview.revenueSeries.map((p,i)=>`${i*700/(overview.revenueSeries.length-1)},${165n-roundedRatio(p.revenue,145n,max||1n)}`).join(" ");return <><polygon points={`0,180 ${pts} 700,180`} fill="url(#revenueFill)"/><polyline points={pts} fill="none" stroke="#b5f23d" strokeWidth="3" strokeLinejoin="round"/></>})()}</svg><div className="admin-chart-labels">{overview.revenueSeries.map(point=><span key={point.date}>{point.date.slice(5)}</span>)}</div></article>
        <div className="admin-shortcuts">{[["users","Manage users"],["products","Review products"],["orders","Recent orders"],["activity","View audit log"]].map(([id,label])=><a key={id} href={`/admin?view=${id}`}>{label}<span>→</span></a>)}</div>
        <div className="admin-overview-lists">{[["Recent orders",overview.recentOrders, (r:Row)=>`${r.id} · ${r.email}`, (r:Row)=>money(r.total,String(r.currency||"EUR"))], ["New users",overview.recentUsers,(r:Row)=>String(r.email),(r:Row)=>date(r.created_at)], ["Top products",overview.topProducts,(r:Row)=>String(r.product_name),(r:Row)=>`${r.sales} sales`], ["Latest activity",overview.latestActivity,(r:Row)=>`${r.action} · ${r.entity_type} ${r.entity_id}`,(r:Row)=>date(r.created_at)]].map(([title,list,left,right])=><article className="admin-panel admin-mini-list" key={String(title)}><h2>{String(title)}</h2>{(list as Row[]).length===0?<p>No recent activity.</p>:(list as Row[]).map((item,i)=><div key={i}><span>{(left as (r:Row)=>string)(item)}</span><small>{(right as (r:Row)=>string)(item)}</small></div>)}</article>)}</div>
      </>}
      {section !== "overview" && <>
        {section==="jobs"&&jobStats&&<><div className="admin-stat-grid job-stat-grid">{[["Processed",jobStats.processed],["Pending",jobStats.pending],["Running",jobStats.running],["Failed",jobStats.failed],["Average time",jobStats.averageProcessingMs<1000?`${Math.round(jobStats.averageProcessingMs)} ms`:`${(jobStats.averageProcessingMs/1000).toFixed(2)} sec`]].map(([label,value])=><article className="admin-stat" key={String(label)}><small>{label}</small><strong>{value}</strong></article>)}</div><article className="admin-panel job-recent"><h2>Recently completed</h2>{jobStats.recentCompleted.length===0?<p>No jobs completed yet.</p>:jobStats.recentCompleted.map(job=><div key={String(job.id)}><span>#{job.id} · {job.type}</span><small>{date(job.completedAt)} · {Math.round(Number(job.durationMs)||0)} ms</small></div>)}</article></>}
        <form className="admin-toolbar" onSubmit={e=>{e.preventDefault();setOffset(0);void load(query,filter,0);}}><input value={query} onChange={e=>setQuery(e.target.value)} placeholder={`Search ${currentLabel.toLowerCase()}…`}/>{section==="users"&&<select value={filter} onChange={e=>setFilter(e.target.value)}><option value="">All roles</option><option value="buyer">Customers</option><option value="key_seller">Sellers</option><option value="support">Support</option><option value="admin">Admins</option></select>}{section==="products"&&<select value={filter} onChange={e=>setFilter(e.target.value)}><option value="">All review states</option><option value="pending">Pending</option><option value="approved">Approved</option><option value="rejected">Rejected</option></select>}{section==="refunds"&&<select value={filter} onChange={e=>setFilter(e.target.value)}><option value="">All refund statuses</option><option value="pending">Pending</option><option value="approved">Approved</option><option value="rejected">Rejected</option></select>}{section==="jobs"&&<><select value={filter} onChange={e=>setFilter(e.target.value)}><option value="">All statuses</option><option value="pending">Pending</option><option value="running">Running</option><option value="completed">Completed</option><option value="failed">Failed</option><option value="cancelled">Cancelled</option></select><select value={jobType} onChange={e=>setJobType(e.target.value)}><option value="">All job types</option><option value="wishlist_price_scan">Wishlist price scan</option><option value="order_notifications">Order notifications</option><option value="refund_notification">Refund notifications</option><option value="maintenance_cleanup">Maintenance cleanup</option></select></>}<button className="secondary-button">Search</button></form>
        {busy?<div className="catalog-message">Loading {currentLabel.toLowerCase()}…</div>:rows.length===0?<div className="admin-panel admin-empty">No records found.</div>:<div className="admin-table-wrap"><table className="admin-table"><thead><tr>{(columns[section]||[]).map(([,label])=><th key={label}>{label}</th>)}<th>Actions</th></tr></thead><tbody>{rows.map((row,index)=><tr key={String(row.id??row.slug??index)}>{(columns[section]||[]).map(([field])=><td key={field}>{field==="createdAt"||field==="startedAt"||field==="completedAt"?date(row[field]):field==="price"||field==="total"?money(row[field],String(row.currency||"EUR")):field==="status"? <span className={`admin-badge ${String(row[field]).replaceAll("_","-")}`}>{String(row[field]).replaceAll("_"," ")}</span>:String(row[field]??"—")}</td>)}<td><div className="admin-actions">{section==="jobs"&&<><button onClick={()=>void inspectJob(Number(row.id))}>Details</button>{row.status==="failed"&&<button onClick={()=>void mutate(`/api/admin/jobs/${row.id}/retry`,"POST",{})}>Retry</button>}{row.status==="pending"&&<button onClick={()=>void mutate(`/api/admin/jobs/${row.id}/cancel`,"POST",{},"Cancel this pending job?")}>Cancel</button>}</>}{(section==="users"||section==="sellers")&&<><select aria-label="Change role" defaultValue={String(row.role)} onChange={e=>void mutate(`/api/admin/users/${row.id}`,"PATCH",{role:e.target.value,status:String(row.status)})}><option value="buyer">Customer</option><option value="key_seller">Seller</option><option value="support">Support</option><option value="admin">Admin</option></select><button onClick={()=>void mutate(`/api/admin/users/${row.id}`,"PATCH",{role:String(row.role),status:row.status==="active"?"suspended":"active"},"Confirm this account status change?")}>{row.status==="active"?"Suspend":"Reactivate"}</button></>}{section==="products"&&<select aria-label="Moderation status" value={String(row.status)} onChange={e=>void mutate(`/api/admin/products/${encodeURIComponent(String(row.slug))}`,"PATCH",{status:e.target.value})}><option value="pending">Pending</option><option value="approved">Approve</option><option value="rejected">Reject / remove</option></select>}{section==="orders"&&row.status==="completed"&&<button onClick={()=>void mutate(`/api/admin/orders/${encodeURIComponent(String(row.id))}`,"PATCH",{},"Cancel this order?")}>Cancel</button>}{section==="refunds"&&row.status==="pending"&&<><button onClick={()=>{const note=window.prompt("Internal note (optional)");if(note!==null)void mutate(`/api/admin/refunds/${row.id}`,"PATCH",{status:"approved",note},"Approve this refund and return the order total to the buyer wallet?");}}>Approve</button><button onClick={()=>{const note=window.prompt("Reason for rejecting (saved internally)");if(note!==null)void mutate(`/api/admin/refunds/${row.id}`,"PATCH",{status:"rejected",note},"Reject this refund request?");}}>Reject</button></>}</div></td></tr>)}</tbody></table></div>}
        {section!=="overview"&&!busy&&<div className="admin-pagination"><span>{rows.length?`Showing ${offset+1}–${offset+rows.length}`:"No records"}</span><button disabled={offset===0||busy} onClick={()=>{const next=Math.max(0,offset-25);setOffset(next);void load(query,filter,next);}}>Previous</button><button disabled={!hasMore||busy} onClick={()=>{const next=offset+25;setOffset(next);void load(query,filter,next);}}>Next</button></div>}
      </>}
      {section==="overview"&&busy&&<div className="catalog-message">Loading marketplace data…</div>}
      {section==="jobs"&&jobDetails&&<div className="job-detail-backdrop" role="presentation" onClick={()=>setJobDetails(null)}><section className="admin-panel job-detail-dialog" role="dialog" aria-modal="true" aria-labelledby="job-detail-title" onClick={event=>event.stopPropagation()}><button className="job-detail-close" onClick={()=>setJobDetails(null)}>Close</button><h2 id="job-detail-title">Job #{jobDetails.job.id}</h2><p>{jobDetails.job.type} · {jobDetails.job.status}</p>{jobDetails.job.lastError&&<div className="job-error-detail"><strong>Latest failure</strong><span>{jobDetails.job.lastError}</span></div>}<h3>Attempt history</h3>{jobDetails.history.length===0?<p>No attempts recorded yet.</p>:jobDetails.history.map((entry,index)=><div className="job-history-entry" key={index}><strong>Attempt {entry.attempt} · {entry.outcome}</strong><span>{entry.message} · {Math.round(Number(entry.durationMs)||0)} ms</span><small>{date(entry.createdAt)}</small></div>)}</section></div>}
    </section>
  </main>;
}
