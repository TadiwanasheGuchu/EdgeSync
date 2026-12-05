"use client";

import { Activity, ListChecks, Monitor } from "lucide-react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { createContext, useContext, useEffect, useState, type FormEvent, type ReactNode } from "react";

export interface Session { tenant: string; token: string }

const Context = createContext<Session | null>(null);
export const useSession = () => useContext(Context)!;

const links = [
  { href: "/devices", text: "Devices", Icon: Monitor },
  { href: "/sync", text: "Sync", Icon: Activity },
  { href: "/audit", text: "Audit", Icon: ListChecks },
];

export function Shell({ children }: { children: ReactNode }) {
  const route = usePathname();
  const [current, setCurrent] = useState<Session | null>(null);
  function connect(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const fields = new FormData(event.currentTarget);
    setCurrent({ tenant: String(fields.get("tenant")).trim(), token: String(fields.get("token")).trim() });
    event.currentTarget.reset();
  }

  return <>
    <header className="masthead">
      <strong>EdgeSync</strong>
      <span>Developer console</span>
    </header>
    {current ? <Context.Provider value={current}>
      <div className="navline">
        <nav aria-label="Console">
          {links.map(({ href, text, Icon }) => <Link key={href} href={href} aria-current={route === href ? "page" : undefined}>
            <Icon size={18} aria-hidden="true" />{text}
          </Link>)}
        </nav>
        <div className="tenant"><span>Tenant</span><code>{current.tenant}</code>
          <button className="secondary" onClick={() => setCurrent(null)}>Disconnect</button>
        </div>
      </div>
      <main>{children}</main>
    </Context.Provider> : <main>
      <section className="panel signin">
        <h1>Connect to a tenant</h1>
        <form className="grid gap-3" onSubmit={connect}>
          <label>Tenant ID<input name="tenant" placeholder="Tenant UUID" required pattern="[0-9a-fA-F-]{36}" /></label>
          <label>Keycloak access token<input name="token" type="password" autoComplete="off" required /></label>
          <button className="primary justify-self-start">Connect</button>
        </form>
      </section>
    </main>}
  </>;
}

export async function operator<T>(session: Session, path: string, signal?: AbortSignal, method = "GET", payload?: object): Promise<T> {
  const response = await fetch(`/operator/tenants/${encodeURIComponent(session.tenant)}/${path}`, {
    method,
    signal,
    cache: "no-store",
    headers: { Authorization: `Bearer ${session.token}`, ...(payload ? { "Content-Type": "application/json" } : {}) },
    body: payload ? JSON.stringify(payload) : undefined,
  });
  const result = await response.json().catch(() => null);
  if (!response.ok) {
    if (response.status === 401) throw new Error("The access token is invalid or expired.");
    if (response.status === 403) throw new Error("Your account does not have permission for this tenant.");
    throw new Error(result?.code?.replaceAll("_", " ") || `Request failed (HTTP ${response.status}).`);
  }
  return result as T;
}

export function useReport<T>(path: string | null, generation = 0) {
  const session = useSession();
  const [result, setResult] = useState<{ path: string; generation: number; data?: T; error?: string }>();
  useEffect(() => {
    if (!path) return;
    const request = new AbortController();
    void operator<T>(session, path, request.signal)
      .then((data) => { if (!request.signal.aborted) setResult({ path, generation, data }); })
      .catch((error: Error) => { if (!request.signal.aborted) setResult({ path, generation, error: error.message }); });
    return () => request.abort();
  }, [session, path, generation]);
  const current = result?.path === path ? result : undefined;
  return { data: current?.data, error: current?.error, loading: Boolean(path && current?.generation !== generation) };
}

export const timestamp = (value: string | null) => value ? new Date(value).toISOString().replace("T", " ").slice(0, 19) + " UTC" : "—";

export function Feedback({ error, loading }: { error?: string; loading?: boolean }) {
  return error ? <p role="alert" className="feedback error">{error}</p>
    : loading ? <p role="status" className="feedback muted">Loading…</p> : null;
}
