const saleOrigin = document.body.dataset.saleOrigin;
const qrFormat = ZXing.BarcodeFormat.QR_CODE;
const acceptedAt = new Map();
let lastAcceptedAt;

function isCameraAnswer(event) {
  return (
    event.source === parent &&
    event.origin === saleOrigin &&
    event.data?.type === "sale:camera" &&
    typeof event.data.allowed === "boolean"
  );
}

export function askCamera() {
  return new Promise((resolve) => {
    const listener = (event) => {
      if (!isCameraAnswer(event)) return;
      window.removeEventListener("message", listener);
      resolve(event.data.allowed);
    };
    window.addEventListener("message", listener);
    parent.postMessage({ type: "sale:camera" }, saleOrigin);
  });
}

export async function startScanner(video, { onCode, onProblem }) {
  let stream;
  let reader;
  let stopped = false;
  let scanTimer;

  function stop() {
    if (stopped) return;
    stopped = true;
    clearTimeout(scanTimer);
    reader?.reset();
    stream?.getTracks().forEach((track) => {
      track.stop();
    });
    video.pause();
    video.srcObject = null;
    window.removeEventListener("pagehide", stop);
  }

  function reportCode(code) {
    if (stopped || !code) return;
    const now = Date.now();
    const previous = acceptedAt.get(code);
    if (previous !== undefined && now - previous < 2000) return;
    if (lastAcceptedAt !== undefined && now - lastAcceptedAt < 1500) return;
    for (const [acceptedCode, acceptedTime] of acceptedAt) {
      if (now - acceptedTime >= 2000) acceptedAt.delete(acceptedCode);
    }
    acceptedAt.set(code, now);
    lastAcceptedAt = now;
    navigator.vibrate?.(60);
    onCode(code);
  }

  try {
    stream = await navigator.mediaDevices.getUserMedia({
      video: { facingMode: { ideal: "environment" } },
      audio: false,
    });
    video.srcObject = stream;
    window.addEventListener("pagehide", stop, { once: true });

    const Detector = globalThis.BarcodeDetector;
    if (Detector && typeof Detector.getSupportedFormats === "function") {
      const supported = await Detector.getSupportedFormats().catch(() => []);
      if (supported.includes("qr_code")) {
        let detector;
        try {
          detector = new Detector({ formats: ["qr_code"] });
        } catch {
          detector = null;
        }
        if (detector) {
          await video.play();
          const scan = async () => {
            if (stopped) return;
            try {
              for (const result of await detector.detect(video)) reportCode(result.rawValue);
            } catch {
              if (!stopped) scanTimer = setTimeout(scan, 100);
              return;
            }
            if (!stopped) scanTimer = setTimeout(scan, 100);
          };
          void scan();
          return stop;
        }
      }
    }

    const hints = new Map([[ZXing.DecodeHintType.POSSIBLE_FORMATS, [qrFormat]]]);
    reader = new ZXing.BrowserMultiFormatReader(hints);
    void reader
      .decodeFromVideoElementContinuously(video, (result) => {
        if (result) reportCode(result.getText());
      })
      .catch(() => {
        if (stopped) return;
        stop();
        onProblem("Sin cámara: escribe el código o el folio.");
      });
    return stop;
  } catch {
    stop();
    onProblem("Sin cámara: escribe el código o el folio.");
    return () => {};
  }
}
