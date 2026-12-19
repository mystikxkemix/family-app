import { useRef, useState, type DragEvent, type HTMLAttributes, type KeyboardEvent, type PointerEvent } from 'react';

/** Moves the id at `from` to the place of the id at `to`. */
export function moveId(ids: string[], from: string, to: string): string[] {
  const fromIndex = ids.indexOf(from);
  const toIndex = ids.indexOf(to);
  if (fromIndex < 0 || toIndex < 0 || fromIndex === toIndex) return ids;
  const next = ids.slice();
  next.splice(fromIndex, 1);
  next.splice(toIndex, 0, from);
  return next;
}

/**
 * Puts the `ids` in the given order, in the places they already take in
 * `items`. The other items do not move (the API does the same).
 */
export function applyOrder<T extends { id: string }>(items: T[], ids: string[]): T[] {
  const byId = new Map(items.map((item) => [item.id, item]));
  const places: number[] = [];
  items.forEach((item, index) => {
    if (ids.includes(item.id)) places.push(index);
  });
  const next = items.slice();
  places.forEach((place, i) => {
    const moved = byId.get(ids[i]);
    if (moved) next[place] = moved;
  });
  return next;
}

/**
 * Drag and drop reordering with a handle (HTML5, no dependency). `ids` is the
 * visible order, `onReorder` gets the new order. The handle also works with
 * the arrow keys (up and down).
 */
export function useReorder(ids: string[], onReorder: (next: string[]) => void) {
  const [dragging, setDragging] = useState<string>();
  const [over, setOver] = useState<string>();

  const clear = () => {
    setDragging(undefined);
    setOver(undefined);
  };

  /** Props of the drag handle of the row `id`. */
  const handleProps = (id: string): HTMLAttributes<HTMLElement> & { draggable: true } => ({
    draggable: true,
    onDragStart: (event: DragEvent<HTMLElement>) => {
      event.dataTransfer.effectAllowed = 'move';
      event.dataTransfer.setData('text/plain', id);
      const row = event.currentTarget.closest('li');
      if (row) event.dataTransfer.setDragImage(row, 16, 16);
      setDragging(id);
    },
    onDragEnd: clear,
    onKeyDown: (event: KeyboardEvent<HTMLElement>) => {
      const index = ids.indexOf(id);
      const target = event.key === 'ArrowUp' ? ids[index - 1] : event.key === 'ArrowDown' ? ids[index + 1] : undefined;
      if (target === undefined) return;
      event.preventDefault();
      onReorder(moveId(ids, id, target));
    },
  });

  /** Props of the row `id`, a drop target. */
  const rowProps = (id: string): HTMLAttributes<HTMLLIElement> => ({
    onDragOver: (event: DragEvent<HTMLLIElement>) => {
      if (!dragging) return;
      event.preventDefault();
      event.dataTransfer.dropEffect = 'move';
      if (over !== id) setOver(id);
    },
    onDrop: (event: DragEvent<HTMLLIElement>) => {
      if (!dragging) return;
      event.preventDefault();
      const next = moveId(ids, dragging, id);
      clear();
      if (next !== ids) onReorder(next);
    },
  });

  /** CSS classes of the row `id`: being dragged, or where it would land. */
  const rowClass = (id: string): string => {
    if (id === dragging) return ' dragging';
    if (dragging && id === over) return ids.indexOf(dragging) < ids.indexOf(id) ? ' drop-after' : ' drop-before';
    return '';
  };

  return { handleProps, rowProps, rowClass };
}

/**
 * A long press with a finger (touch only, 500 ms, cancelled when the finger
 * moves). `consumeClick()` is true once after a long press: the click that
 * follows must then be ignored.
 */
export function useLongPress(onLongPress: () => void, delay = 500) {
  const timer = useRef<number | undefined>(undefined);
  const origin = useRef<{ x: number; y: number } | undefined>(undefined);
  const fired = useRef(false);

  const cancel = () => {
    window.clearTimeout(timer.current);
    timer.current = undefined;
  };

  const pressProps = {
    onPointerDown: (event: PointerEvent<HTMLElement>) => {
      if (event.pointerType !== 'touch') return;
      fired.current = false;
      origin.current = { x: event.clientX, y: event.clientY };
      cancel();
      timer.current = window.setTimeout(() => {
        timer.current = undefined;
        fired.current = true;
        onLongPress();
      }, delay);
    },
    onPointerMove: (event: PointerEvent<HTMLElement>) => {
      const start = origin.current;
      if (timer.current !== undefined && start && Math.hypot(event.clientX - start.x, event.clientY - start.y) > 10) cancel();
    },
    onPointerUp: cancel,
    onPointerCancel: cancel,
    onPointerLeave: cancel,
    // A long press opens the browser menu on some phones: keep ours only.
    onContextMenu: (event: { preventDefault: () => void }) => {
      if (timer.current !== undefined || fired.current) event.preventDefault();
    },
  };

  const consumeClick = (): boolean => {
    const wasLong = fired.current;
    fired.current = false;
    return wasLong;
  };

  return { pressProps, consumeClick };
}
