import { useRef, useState, type TouchEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useSession } from "@/features/identity/auth";
import { runtimeIdentity } from "@/features/application-runtime/protocol/runtime-invalidation";
import type { Destinations, Feed } from "./destinations";

export function useFeedGestures(nav: Destinations, open: (box: Feed) => void) {
  const client = useQueryClient();
  const session = useSession();
  const [distance, setDistance] = useState(0);
  const [refreshing, setRefreshing] = useState(false);
  const start = useRef<{
    x: number;
    y: number;
    atTop: boolean;
    page: string;
  } | null>(null);
  function reset() {
    start.current = null;
    setDistance(0);
  }
  function onTouchStart(event: TouchEvent<HTMLElement>) {
    const target = event.target;
    const touch = event.touches[0];
    if (
      !nav.box ||
      event.touches.length !== 1 ||
      refreshing ||
      !(target instanceof Element) ||
      target.closest(
        'input,textarea,select,[role="combobox"],[data-slot="popover-content"]',
      ) ||
      !event.currentTarget.contains(target) ||
      touch.clientX < 22
    )
      return reset();
    const scroller = target.closest(".workspace-tab");
    if (!scroller) return;
    start.current = {
      x: touch.clientX,
      y: touch.clientY,
      atTop: scroller.scrollTop <= 0,
      page: nav.id,
    };
  }
  function onTouchMove(event: TouchEvent<HTMLElement>) {
    const origin = start.current;
    if (!origin?.atTop) return;
    const touch = event.touches[0];
    const dy = touch.clientY - origin.y;
    if (Math.abs(touch.clientX - origin.x) > Math.abs(dy)) return;
    setDistance(Math.min(72, Math.max(0, dy / 2)));
  }
  function onTouchEnd(event: TouchEvent<HTMLElement>) {
    const origin = start.current;
    reset();
    if (!origin || !nav.box || origin.page !== nav.id) return;
    const touch = event.changedTouches[0];
    const dx = touch.clientX - origin.x;
    const dy = touch.clientY - origin.y;
    if (Math.abs(dx) > 64 && Math.abs(dx) > Math.abs(dy) * 1.8) {
      const next =
        nav.available[nav.available.indexOf(nav.box) + (dx < 0 ? 1 : -1)];
      if (next) open(next);
    } else if (origin.atTop && dy >= 104 && dy > Math.abs(dx) * 1.8) {
      setRefreshing(true);
      void client
        .refetchQueries({
          queryKey: ["protocol-v3", runtimeIdentity(session), "approval"],
          type: "active",
          predicate: (query) => query.queryKey[4] === nav.id,
        })
        .finally(() => setRefreshing(false));
    }
  }
  return {
    gestures: { onTouchStart, onTouchMove, onTouchEnd, onTouchCancel: reset },
    distance,
    refreshing,
  };
}
