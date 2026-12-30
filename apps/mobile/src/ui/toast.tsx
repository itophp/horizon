import { useCallback, useEffect, useRef, useState } from "react";
import { CircleAlert, CircleCheck, Info } from "lucide-react";
import { Alert } from "@/components/ui/alert";

const icons = { error: CircleAlert, success: CircleCheck, info: Info };
const duration = 3600;
type Tone = keyof typeof icons;
type Notice = { id: number; message: string; tone: Tone };

export function useMobileToast() {
  const [notice, setNotice] = useState<Notice>();
  const sequence = useRef(0);
  const notify = useCallback((message: string, tone: Tone = "error") => {
    setNotice({ id: ++sequence.current, message, tone });
  }, []);
  const dismiss = useCallback(() => setNotice(undefined), []);

  useEffect(() => {
    if (!notice) return;
    const timer = window.setTimeout(dismiss, duration);
    return () => window.clearTimeout(timer);
  }, [notice, dismiss]);

  // Keep the live region in its workspace tab so switching tabs hides it.
  const Icon = notice && icons[notice.tone];
  const toast =
    notice && Icon ? (
      <div className="mobile-toast-layer" key={notice.id}>
        <Alert
          className="mobile-toast"
          role={notice.tone === "error" ? "alert" : "status"}
          aria-atomic="true"
          data-tone={notice.tone}
          style={{ animationDuration: duration + "ms" }}
        >
          <Icon aria-hidden />
          <span>{notice.message}</span>
        </Alert>
      </div>
    ) : null;
  return { notify, dismiss, toast };
}
