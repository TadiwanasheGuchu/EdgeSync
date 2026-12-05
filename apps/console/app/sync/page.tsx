"use client";

import Link from "next/link";
import { ArrowUpRight, RotateCw } from "lucide-react";
import { useState } from "react";
import { Feedback, timestamp, useReport } from "../session";

type Bucket = { at: string; applied: number; conflicts: number };
type Health = { sampledAt: string; hours: number; head: string; retentionFloor: string; buckets: Bucket[] };

export default function Sync() {
  const [hours, setHours] = useState(24);
  const [generation, refresh] = useState(0);
  const report = useReport<Health>(`sync-health?hours=${hours}`, generation);
  const buckets = report.data?.buckets ?? [];
  const maximum = Math.max(1, ...buckets.flatMap(({ applied, conflicts }) => [applied, conflicts]));
  const range = report.data ? new URLSearchParams({
    from: new Date(Date.parse(report.data.sampledAt) - hours * 3600000).toISOString(),
    to: report.data.sampledAt,
  }) : null;
  return <>
    <div className="page-title"><h1>Sync health</h1><button className="secondary" onClick={() => refresh(generation + 1)}><RotateCw size={16} />Refresh</button></div>
    <section className="panel">
      <div className="toolbar">
        <label>Time window<select value={hours} onChange={(event) => setHours(Number(event.target.value))}>
          <option value={1}>Last hour</option><option value={24}>Last 24 hours</option><option value={168}>Last 7 days</option>
        </select></label>
        {report.data && <span className="muted">Sampled <code>{timestamp(report.data.sampledAt)}</code></span>}
        {range && <Link className="secondary ml-auto" href={`/audit?${range}`}>View audit window<ArrowUpRight size={16} /></Link>}
      </div>
      <Feedback error={report.error} loading={report.loading} />
      {report.data && <>
        <div className="metrics"><span>Committed head <code>{report.data.head}</code></span>
          <span>Retention floor <code>{report.data.retentionFloor}</code></span></div>
        <div className="scroll" role="region" aria-label="Hourly sync outcomes" tabIndex={0}>
          <table><thead><tr><th>Hour starting (UTC)</th><th>Applied writes</th><th>Conflicts</th></tr></thead>
            <tbody>{buckets.map((point) => <tr key={point.at}>
              <td><code>{timestamp(point.at)}</code></td>
              <td><div className="bar-value"><code>{point.applied}</code><span aria-hidden="true" className="bar" style={{ width: `${100 * point.applied / maximum}%` }} /></div></td>
              <td><div className="bar-value"><code>{point.conflicts}</code><span aria-hidden="true" className="bar conflict" style={{ width: `${100 * point.conflicts / maximum}%` }} /></div></td>
            </tr>)}
              {!buckets.length && <tr><td colSpan={3}>No sync outcomes recorded in this window.</td></tr>}
            </tbody>
          </table>
        </div>
        <p className="feedback muted">Hours with no recorded sync outcomes are omitted.</p>
      </>}
    </section>
  </>;
}
