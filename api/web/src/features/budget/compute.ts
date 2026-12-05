// Live preview of the budget numbers while the page is being edited. It mirrors
// computeBudget in api/internal/api/budget.go: after a save, the page shows the
// numbers of the server again (they are the reference for every client).

import type { BudgetLine, BudgetMember, BudgetResults } from '../../lib/types';

/** The transfer is rounded up to the next €10. */
const transferStep = 1000;

/** Monthly part of a line: one payment divided by the months, to the nearest cent. */
export function monthlyPart(line: Pick<BudgetLine, 'amount' | 'every'>): number {
  const every = Math.max(line.every, 1);
  return Math.floor((line.amount + Math.floor(every / 2)) / every);
}

/** Splits by weights, rounded down; the cents left go to the first members. */
function splitAmount(amount: number, weights: number[]): number[] {
  const totalWeight = weights.reduce((sum, weight) => sum + weight, 0);
  const parts = weights.map(() => 0);
  if (totalWeight === 0) return parts;
  let left = amount;
  weights.forEach((weight, i) => {
    parts[i] = Math.floor((amount * weight) / totalWeight);
    left -= parts[i];
  });
  for (let i = 0; left > 0 && parts.length > 0; i = (i + 1) % parts.length) {
    if (weights[i] > 0) {
      parts[i]++;
      left--;
    }
  }
  return parts;
}

function roundUp(amount: number, step: number): number {
  return amount <= 0 ? 0 : Math.ceil(amount / step) * step;
}

/** Lines are keyed by id; a new line (no id yet) uses its index ("#3"). */
export function lineKey(line: BudgetLine, index: number): string {
  return line.id || `#${index}`;
}

/** Shares, transfers and totals of a month, like the server computes them. */
export function computeBudget(members: BudgetMember[], lines: BudgetLine[]): BudgetResults {
  const results: BudgetResults = {
    members: members.map((member) => ({ userId: member.userId, share: 0, transfer: 0, left: 0, lines: {} })),
    monthly: {},
    total: 0,
    card: 0,
    transfer: 0,
    savings: 0,
  };
  const ratio = members.map((member) => member.percent);
  const equal = members.map(() => 1);
  lines.forEach((line, index) => {
    const key = lineKey(line, index);
    const monthly = monthlyPart(line);
    results.monthly[key] = monthly;
    results.total += monthly;
    if (line.payment === 'card') results.card += monthly;
    else if (line.payment === 'savings') results.savings += monthly;
    else results.transfer += monthly;
    splitAmount(monthly, line.split === 'equal' ? equal : ratio).forEach((part, i) => {
      results.members[i].lines[key] = part;
      results.members[i].share += part;
    });
  });
  members.forEach((member, i) => {
    const result = results.members[i];
    result.transfer = roundUp(result.share, transferStep) + member.extra;
    result.left = member.salary - result.transfer;
  });
  return results;
}
