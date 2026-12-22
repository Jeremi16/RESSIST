type Task = { status?: string; completed?: boolean; deadline?: string };

export function isCompletedTask(t: Task): boolean {
  return t?.status === "completed" || !!t?.completed;
}

export function isMissedTask(t: Task): boolean {
  return t?.status === "missed";
}

/** Belum selesai dan sudah lewat; "missed" dari backend selalu termasuk. */
export function isOverdueTask(t: Task): boolean {
  if (isCompletedTask(t)) return false;
  return isMissedTask(t) || new Date(t.deadline ?? "").getTime() < Date.now();
}

export function isTerlewatTask(t: Task): boolean {
  return isOverdueTask(t);
}

export function isMendatangTask(t: Task): boolean {
  return !isCompletedTask(t) && !isOverdueTask(t);
}
