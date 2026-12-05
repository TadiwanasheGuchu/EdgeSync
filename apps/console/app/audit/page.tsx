import { Audit } from "./view";

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const parameters = await searchParams;
  return <Audit initialFrom={typeof parameters.from === "string" ? parameters.from : undefined}
    initialTo={typeof parameters.to === "string" ? parameters.to : undefined} />;
}
