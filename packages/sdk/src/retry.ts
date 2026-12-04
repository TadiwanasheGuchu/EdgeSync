export function retryDelay(attempt: number, retryAfter: number, random: number): number {
  const ceiling = Math.min(60000, 500 * 2 ** Math.min(attempt, 7));
  return Math.max(random * ceiling, retryAfter);
}
