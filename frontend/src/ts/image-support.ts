// 1x1 lossless JXL
const JXL_PIXEL = "data:image/jxl;base64,/woAEAwExY0IAAEAHABLGIsVwhAO";

let jxlSupported = false;
let jxlDetected = false;

/**
 * Checks once whether the browser can display JXL images by loading a 1x1 JXL.
 */
const jxlDetection = new Promise<void>((resolve) => {
    const img = new Image();
    img.onload = () => {
        jxlSupported = img.naturalWidth === 1;
        jxlDetected = true;
        resolve();
    };
    img.onerror = () => {
        jxlDetected = true;
        resolve();
    };
    img.src = JXL_PIXEL;
});

// Hold requests made before detection finishes, so they send the right value
document.addEventListener("htmx:confirm", (e) => {
    if (jxlDetected) return;

    const evt = e as CustomEvent<{ issueRequest: () => void }>;
    evt.preventDefault();
    jxlDetection.then(() => evt.detail.issueRequest());
});

/**
 * Reports whether the browser can display JXL images.
 */
function supportsJXL(): boolean {
    return jxlSupported;
}

export { supportsJXL };
