import { useCallback, useRef, useState } from 'react';

/**
 * The width of an element's content box, in whole pixels, kept current as it
 * resizes. Attach the returned ref to the element; the width is undefined
 * until it is mounted. The first measurement is taken while React commits, so
 * whatever depends on it is drawn right on the first paint.
 */
export function useElementWidth<T extends HTMLElement>(): [(element: T | null) => void, number | undefined] {
  const [width, setWidth] = useState<number>();
  const observer = useRef<ResizeObserver | null>(null);
  const ref = useCallback((element: T | null) => {
    observer.current?.disconnect();
    observer.current = null;
    if (!element) return;
    setWidth(element.clientWidth);
    observer.current = new ResizeObserver(([entry]) => setWidth(Math.floor(entry.contentRect.width)));
    observer.current.observe(element);
  }, []);
  return [ref, width];
}
