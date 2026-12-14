import { formatRFC3339 } from "date-fns/formatRFC3339";
import htmx from "htmx.org";
import "htmx-ext-sse";
import type { TimeFormat } from "./clock";
import { initClock } from "./clock";
import {
    addFullscreenEventListener,
    fullscreenAPI,
    toggleFullscreen,
} from "./fullscreen";
import fullyKiosk from "./fullykiosk";
import { livePhoto } from "./live-photo";
import {
    disableAssetNavigationButtons,
    enableAssetNavigationButtons,
    initMenu,
    toggleAssetOverlay,
    toggleRedirectsOverlay,
} from "./menu";
import { registerVideoMuteApi, toggleMute } from "./mute";
import {
    assetRequestStarted,
    getUserPauseCount,
    initPolling,
    isPollingPausedByUser,
    pausePolling,
    resetProgressWhilePaused,
    resumePolling,
    startPolling,
    stopPolling,
    togglePolling,
    triggerNewAsset,
    videoHandler,
} from "./polling";
import { initFramePreload, isSwapDeferred } from "./preload";
import { tryRecoveryMode } from "./recovery";
import { sleepMode } from "./sleep";
import { preventSleep } from "./wakelock";
import { weatherRotationPosition } from "./weather";

("use strict");

interface HTMXEvent extends Event {
    detail: {
        xhr?: XMLHttpRequest;
        successful: boolean;
        parameters: FormData;
        method: string;
        pathInfo: {
            requestPath: string;
        };
    };
}

enum customKeyboardActions {
    MUTE = "mute",
    REDIRECTS = "redirects",
    PAUSE = "pause",
    MORE_INFO = "more-info",
    FULLSCREEN = "fullscreen",
}

/**
 * Configuration data for managing the kiosk display and behavior
 */
type KioskData = {
    debug: boolean;
    debugVerbose: boolean;
    version: string;
    langCode: string;
    params: Record<string, unknown>;
    duration: number;
    disableNavigation: boolean;
    disableScreensaver: boolean;
    showDate: boolean;
    dateFormat: string;
    showTime: boolean;
    timeFormat: TimeFormat;
    showSeconds: boolean;
    showAmPm: boolean;
    clockSource: "client" | "server";
    transition: string;
    showMoreInfo: boolean;
    showRedirects: boolean;
    livePhotos: boolean;
    livePhotoLoopDelay: number;
    burnInInterval: number;
    burnInDuration: number;
    httpTimeout: number;
    upArrowAction: string;
    downArrowAction: string;
};

const MAX_FRAMES: number = 2 as const;

const TIMEOUT_RETRIES: number = 2 as const;
const timeouts: Record<string, number> = {};

const FAILED_REQUEST_RETRIES: number = 3 as const;
let consecutiveFailedRequests = 0;

// Set while asset requests fail (e.g. Immich is offline), so other requests
// that succeed, such as /refresh/check, don't hide the offline icon. Cleared
// while the user has paused, as no asset requests run then to clear it.
let assetRequestsFailing = false;

// Set when an asset request swaps in an error page or a message instead of
// an asset. Sent with each request, so the server only keeps the screen as
// it is while Immich is offline when an asset is on screen.
let messageShown = false;

// Parse kiosk data from the HTML element
const kioskData: KioskData = JSON.parse(
    document.getElementById("kiosk-data")?.textContent || "{}",
);

// Set polling interval based on the duration rate in kiosk data
const pollInterval = htmx.parseInterval(`${kioskData.duration}s`);

// Cache DOM elements for better performance
const documentBody = document.body;
const fullscreenButton = htmx.find(
    ".navigation--fullscreen",
) as HTMLElement | null;
const fullScreenButtonSeperator = htmx.find(
    ".navigation--fullscreen-separator",
) as HTMLElement | null;
const kioskContainer = htmx.find("#kiosk-container") as HTMLElement | null;
const kiosk = htmx.find("#kiosk") as HTMLElement | null;
const menu = htmx.find(".navigation") as HTMLElement | null;
const menuInteraction = htmx.find(
    "#navigation-interaction-area--menu",
) as HTMLElement | null;
const menuPausePlayButton = htmx.find(
    ".navigation--play-pause",
) as HTMLElement | null;
const nextImageMenuButton = htmx.find(
    ".navigation--next-asset",
) as HTMLElement | null;
const prevImageMenuButton = htmx.find(
    ".navigation--prev-asset",
) as HTMLElement | null;
const toggleMuteMenuButton = htmx.find(
    ".navigation--mute",
) as HTMLElement | null;
const moreInfoButton = htmx.find(
    ".navigation--more-info",
) as HTMLElement | null;
const linksButton = htmx.find(".navigation--links") as HTMLElement | null;
const offlineSVG = htmx.find("#offline") as HTMLElement | null;

let requestInFlight = false;
// User pause count when the current asset request began.
let userPausesAtRequestStart = 0;

let burnInTimerId: number | null = null;

/**
 * Initialize Kiosk functionality
 * @description Sets up kiosk by configuring:
 * - Debug logging if verbose mode enabled
 * - Clock display with configured date/time settings
 * - Screen sleep prevention if enabled
 * - Service worker registration for offline functionality
 * - Fullscreen capability checking and button setup
 * - Image polling with configured interval
 * - Navigation menu initialization
 * - Event listener registration for interactivity
 * @returns {Promise<void>} Promise that resolves when initialization is complete
 */
async function init(): Promise<void> {
    if (kioskData.debugVerbose) {
        htmx.logAll();
    }

    registerVideoMuteApi();

    const MILLISECONDS_PER_SECOND = 1000;
    const TIMEOUT_GRACE_FACTOR = 3;

    if (kioskData.httpTimeout <= 0) {
        htmx.config.timeout = 0;
    } else {
        htmx.config.timeout =
            kioskData.httpTimeout *
            MILLISECONDS_PER_SECOND *
            TIMEOUT_GRACE_FACTOR;
    }

    if (
        kioskData.clockSource === "client" &&
        (kioskData.showDate || kioskData.showTime)
    ) {
        initClock(
            kioskData.showDate,
            kioskData.dateFormat,
            kioskData.showTime,
            kioskData.timeFormat,
            kioskData.showSeconds,
            kioskData.showAmPm,
            kioskData.langCode,
        );
    }

    if ("serviceWorker" in navigator) {
        navigator.serviceWorker
            .register("/assets/js/sw.js", { scope: "/" })
            .then(
                () => {
                    console.log("ServiceWorker registration successful");
                },
                (err) => {
                    console.log("ServiceWorker registration failed: ", err);
                },
            );

        navigator.serviceWorker
            .getRegistrations()
            .then((registrations) => {
                for (const registration of registrations) {
                    if (!registration.scope.endsWith("/assets/js/")) {
                        continue;
                    }
                    registration.unregister();
                }
            })
            .catch(() => {
                /* nothing we can do */
            });
    }

    if (!fullscreenAPI.requestFullscreen) {
        fullscreenButton?.remove();
        fullScreenButtonSeperator?.remove();
    }

    if (pollInterval) {
        initPolling(pollInterval, kiosk, menu);
    } else {
        console.error("Could not start polling");
    }

    initMenu(
        kioskData.disableNavigation,
        nextImageMenuButton as HTMLElement,
        prevImageMenuButton as HTMLElement,
        kioskData.showMoreInfo,
        handleInfoKeyPress,
        handleRedirectsKeyPress,
    );

    initFramePreload(restartPollingAfterDeferredSwap);

    addEventListeners();

    if (kioskData.livePhotos) livePhoto(kioskData.livePhotoLoopDelay);

    // Burn-in prevention
    if (kioskData.burnInInterval > 0 && kioskData.burnInDuration > 0) {
        burnInCycle();
    }

    if (kioskData.disableScreensaver) {
        preventSleep();
    }
}

function burnInCycle() {
    if (burnInTimerId !== null) {
        clearTimeout(burnInTimerId);
        burnInTimerId = null;
    }
    const runBurnInCycle = () => {
        document.body.classList.add("burn-in-dim");
        console.debug("Burn-in cycle started");

        setTimeout(() => {
            document.body.classList.remove("burn-in-dim");
            console.debug("Burn-in cycle ended");

            burnInTimerId = setTimeout(
                runBurnInCycle,
                kioskData.burnInInterval * 1000,
            );
        }, kioskData.burnInDuration * 1000);
    };

    burnInTimerId = setTimeout(runBurnInCycle, kioskData.burnInInterval * 1000);
}

/**
 * Handler for fullscreen button clicks
 * @description Toggles fullscreen mode for the document body using the browser's fullscreen API
 * The button state is automatically updated based on fullscreen status
 */
function handleFullscreenClick(): void {
    toggleFullscreen(documentBody, fullscreenButton);
}

/**
 * Handles toggling of overlays with associated polling state management
 * @param overlayClass - CSS class name that identifies the overlay
 * @param toggleFn - Function to toggle the overlay visibility
 * @description Manages overlay state by:
 * - Checking current polling and overlay states
 * - Toggling polling if needed based on overlay state
 * - Toggling the overlay visibility
 */
function handleOverlayToggle(overlayClass: string, toggleFn: () => void): void {
    const isPollingPaused = document.body.classList.contains("polling-paused");
    const isOverlayOpen = document.body.classList.contains(overlayClass);

    if (isPollingPaused && isOverlayOpen) {
        togglePolling();
        toggleFn();
    } else {
        if (!isPollingPaused) {
            togglePolling();
        }
        toggleFn();
    }
}

/**
 * Handles keyboard shortcut for toggling image info overlay
 * @description Toggles the image info overlay and manages polling state
 * when 'i' key is pressed
 */
function handleInfoKeyPress(): void {
    handleOverlayToggle("more-info", toggleAssetOverlay);
}

/**
 * Handles keyboard shortcut for toggling redirects overlay
 * @description Toggles the redirects overlay and manages polling state
 * when 'r' key is pressed
 */
function handleRedirectsKeyPress(): void {
    handleOverlayToggle("redirects-open", toggleRedirectsOverlay);
}

function keyboardActionPause(e: KeyboardEvent): void {
    e.preventDefault();
    togglePolling(true);
}

function keyboardActionInfo(e: KeyboardEvent): void {
    if (!kioskData.showMoreInfo) return;
    if (e.ctrlKey || e.metaKey) return;
    e.preventDefault();
    handleInfoKeyPress();
}

function keyboardActionRedirects(e: KeyboardEvent): void {
    if (!kioskData.showRedirects) return;
    if (e.ctrlKey || e.metaKey) return;
    e.preventDefault();
    handleRedirectsKeyPress();
}

function keyboardActionMute(e: KeyboardEvent): void {
    if (!toggleMuteMenuButton) return;
    e.preventDefault();
    toggleMute();
}

function keyboardActionFullscreen(e: KeyboardEvent): void {
    e.preventDefault();
    handleFullscreenClick();
}

function handleCustomKeyboardAction(
    e: KeyboardEvent,
    customKeyboardAction: string,
): void {
    switch (customKeyboardAction) {
        case customKeyboardActions.MUTE:
            keyboardActionMute(e);
            break;
        case customKeyboardActions.REDIRECTS:
            keyboardActionRedirects(e);
            break;
        case customKeyboardActions.PAUSE:
            keyboardActionPause(e);
            break;
        case customKeyboardActions.MORE_INFO:
            keyboardActionInfo(e);
            break;
        case customKeyboardActions.FULLSCREEN:
            keyboardActionFullscreen(e);
            break;
        default:
            break;
    }
}

/**
 * Add event listeners to Kiosk elements
 * @description Sets up all interactive behaviors and event handling:
 * - Menu interaction for polling control via clicks
 * - Keyboard shortcuts (Space for polling, 'i' for info overlay)
 * - Fullscreen mode toggling via button
 * - Image overlay visibility control
 * - HTMX error handling for offline detection
 * - Server connectivity status monitoring and display
 * - Mute button handling
 */
function addEventListeners(): void {
    // Unable to send ajax. probably offline.
    htmx.on("htmx:sendError", () => {
        releaseRequestLock();

        if (!offlineSVG) {
            console.error("offline svg missing");
            return;
        }

        offlineSVG.classList.add("offline");
    });

    // Server online check. Fires after every AJAX request.
    htmx.on("htmx:afterRequest", (event: Event) => {
        const e = event as HTMXEvent;
        if (!offlineSVG) {
            console.error("offline svg missing");
            return;
        }

        const isAssetRequest = isAssetRequestPath(
            e.detail.pathInfo.requestPath,
        );

        if (e.detail.successful) {
            if (isAssetRequest || isPollingPausedByUser()) {
                assetRequestsFailing = false;
            }
            if (!assetRequestsFailing) {
                offlineSVG.classList.remove("offline");
            }
            timeouts[e.detail.pathInfo.requestPath] = 0;
            consecutiveFailedRequests = 0;
        } else {
            if (isAssetRequest) {
                assetRequestsFailing = true;
            }
            offlineSVG.classList.add("offline");
            consecutiveFailedRequests += 1;
            if (consecutiveFailedRequests > FAILED_REQUEST_RETRIES) {
                consecutiveFailedRequests = 0;
                tryRecoveryMode();
            }
        }
    });

    htmx.on("htmx:afterSwap", (event: Event) => {
        if (event.target !== kiosk) return;

        // htmx marks swapped-in elements with addedClass until they settle.
        const frame = kiosk?.querySelector(
            `:scope > .frame.${htmx.config.addedClass}`,
        );
        if (!frame) return;

        messageShown =
            frame.classList.contains("frame-error") ||
            frame.classList.contains("frame-message");
    });

    htmx.on("htmx:beforeSend", (event: Event) => {
        const e = event as HTMXEvent;
        if (isAssetRequestPath(e.detail?.pathInfo?.requestPath || "")) {
            assetRequestStarted();
        }
    });

    htmx.on("htmx:afterRequest", (event: Event) => {
        const e = event as HTMXEvent;
        const path = e.detail?.pathInfo?.requestPath || "";

        // Timeouts, aborts and error responses never swap, so after-swap
        // won't release the lock. Successful responses keep it until their
        // (possibly deferred) swap.
        if (!e.detail?.successful && isAssetRequestPath(path)) {
            releaseRequestLock();
        }

        // Deferred swaps restart polling via initFramePreload instead.
        if (isSwapDeferred(e.detail?.xhr)) return;

        restartPollingForAssetRequest(path);
    });

    htmx.on("htmx:timeout", (event: Event) => {
        const e = event as HTMXEvent;

        let currentTimeout = timeouts[e.detail.pathInfo.requestPath];

        currentTimeout =
            currentTimeout === undefined || Number.isNaN(currentTimeout)
                ? 1
                : currentTimeout + 1;

        timeouts[e.detail.pathInfo.requestPath] = currentTimeout;

        if (currentTimeout > TIMEOUT_RETRIES) {
            // window.location.reload();
            consecutiveFailedRequests = 0;
            tryRecoveryMode();
        }
    });

    if (kioskData.disableNavigation) {
        console.log("Navigation disabled");
        return;
    }

    // Pause/resume polling and show/hide menu
    menuInteraction?.addEventListener("click", () => togglePolling());
    menuPausePlayButton?.addEventListener("click", () => togglePolling());

    document.addEventListener("keydown", (e) => {
        if (e.target !== document.body) return;

        const isMoreInfoOpen = document.body.classList.contains("more-info");
        const isRedirectsOpen =
            document.body.classList.contains("redirects-open");

        switch (e.code) {
            case "KeyP":
                if (!e.shiftKey) {
                    // Regular P
                    e.preventDefault();
                    pausePolling(true);
                } else {
                    // Shift + P
                    e.preventDefault();
                    resumePolling(true);
                }
                break;

            case "Space":
                e.preventDefault();
                togglePolling(true);
                break;

            case "KeyI":
                keyboardActionInfo(e);
                break;

            case "KeyR":
                keyboardActionRedirects(e);
                break;

            case "KeyM":
                keyboardActionMute(e);
                break;

            case "KeyF":
                if (!e.ctrlKey && !e.metaKey) {
                    keyboardActionFullscreen(e);
                }
                break;

            case "ArrowUp":
                if (isMoreInfoOpen || isRedirectsOpen) return;
                handleCustomKeyboardAction(e, kioskData.upArrowAction);
                break;
            case "ArrowDown":
                if (isMoreInfoOpen || isRedirectsOpen) return;
                handleCustomKeyboardAction(e, kioskData.downArrowAction);
                break;
        }
    });

    // Fullscreen
    fullscreenButton?.addEventListener("click", handleFullscreenClick);
    addFullscreenEventListener(fullscreenButton);

    // Toggle mute
    toggleMuteMenuButton?.addEventListener("click", toggleMute);

    // More info overlay
    moreInfoButton?.addEventListener("click", () => toggleAssetOverlay());

    // Links overlay
    linksButton?.addEventListener("click", () => toggleRedirectsOverlay());
}

/**
 * Performs DOM cleanup to prevent memory leaks
 * @description Performs two cleanup operations:
 * 1. Removes any script tags in the kiosk element after 1 second delay
 * 2. Removes oldest frame element when total frames exceed MAX_FRAMES
 *
 * This helps maintain optimal performance by preventing too many
 * elements accumulating in the DOM over time.
 *
 * @returns {Promise<void>} Resolves when cleanup is complete
 * @throws {Error} If frame removal operation fails
 */
async function cleanupFrames(): Promise<void> {
    const kioskScripts = htmx.findAll(kiosk as HTMLElement, "script");
    if (kioskScripts?.length) {
        kioskScripts.forEach((s) => {
            setTimeout(() => s.remove(), 1000);
        });
    }

    const frames = htmx.findAll(".frame");
    if (!frames?.length) {
        console.debug("No frames found to clean up");
        return;
    }

    if (frames.length > MAX_FRAMES) {
        const toRemove = kioskData.transition.startsWith("push")
            ? frames.length - 1
            : 0;
        try {
            frames[toRemove].remove();
        } catch (error) {
            console.error("Failed to remove frame:", error);
        }
    }
}

/**
 * Restarts polling after a deferred swap. If the user paused after the
 * request began and is still paused, polling stays paused but its progress
 * is reset for the new image.
 * @param {string} path Request path of the completed request
 */
function restartPollingAfterDeferredSwap(path: string): void {
    const pausedSinceRequestStart =
        getUserPauseCount() !== userPausesAtRequestStart;

    if (isPollingPausedByUser() && pausedSinceRequestStart) {
        if (isAssetRequestPath(path)) resetProgressWhilePaused();
        return;
    }

    restartPollingForAssetRequest(path);
}

/**
 * Restarts polling if the path is an asset request (new|offline|previous).
 * @param {string} path Request path of the completed request
 */
function restartPollingForAssetRequest(path: string): void {
    if (isAssetRequestPath(path)) {
        startPolling();
    }
}

/**
 * Returns whether the path is an asset request (new|offline|previous).
 * @param {string} path Request path
 */
function isAssetRequestPath(path: string): boolean {
    return /^\/asset\/(new|offline|previous)$/.test(path);
}

/**
 * Sets a lock to prevent concurrent requests
 * @param {HTMXEvent} e Event object that triggered the request
 * @description Request management function that coordinates:
 * - Concurrent request prevention via locking
 * - Polling pause during active requests
 * - Navigation control disabling
 * - Request lock state management
 * @throws {Error} If request lock is already set
 */
function setRequestLock(e: HTMXEvent): void {
    const path = e.detail?.pathInfo?.requestPath || "";

    // Do not lock for non-asset requests (new|offline|previous)
    if (!isAssetRequestPath(path)) {
        return;
    }

    if (requestInFlight) {
        e.preventDefault();
        return;
    }

    userPausesAtRequestStart = getUserPauseCount();

    pausePolling(false);

    disableAssetNavigationButtons();

    requestInFlight = true;
}

/**
 * Releases the request lock after a request completes
 * @description Request cleanup function that:
 * - Re-enables navigation button controls
 * - Clears the request lock flag
 * - Restores normal kiosk operation state
 */
function releaseRequestLock(): void {
    enableAssetNavigationButtons();

    requestInFlight = false;
}

/**
 * Checks if there are enough history entries to navigate back
 * @param {HTMXEvent} e Event object for the history navigation request
 * @description Navigation safety check that ensures:
 * - Sufficient history depth exists before navigation
 * - No active requests are in progress
 * - Sets request lock when navigation is permitted
 */
function checkHistoryExists(e: HTMXEvent): void {
    const historyItems = htmx.findAll(
        ".kiosk-history--entry",
    ) as NodeListOf<HTMLInputElement>;
    if (
        requestInFlight ||
        historyItems.length < 2 ||
        (historyItems.length > 0 && historyItems[0].value[0] === "*")
    ) {
        e.preventDefault();
        return;
    }

    setRequestLock(e);
}

/**
 * Browser viewport dimensions
 * @description Contains current window dimensions:
 * - client_width: Width of the browser viewport in pixels
 * - client_height: Height of the browser viewport in pixels
 */
type BrowserData = {
    client_time: string;
    client_width: number;
    client_height: number;
    client_message_shown: boolean;
    fully_version?: string;
    fully_webview_version?: string;
    fully_android_version?: string;
    fully_screen_orientation?: number;
    fully_screen_brightness?: number;
};

/**
 * Returns the current browser viewport dimensions and, if available, Fully Kiosk Browser details.
 *
 * When debug mode is enabled and Fully Kiosk Browser integration is present, the returned object includes version, orientation, and brightness information from the browser.
 *
 * @returns An object containing the viewport width and height, and optionally Fully Kiosk Browser details.
 */
function clientData(): BrowserData {
    const data: BrowserData = {
        client_time: formatRFC3339(new Date()),
        client_width: fullyKiosk.getDisplayDimensions().width,
        client_height: fullyKiosk.getDisplayDimensions().height,
        client_message_shown: messageShown,
    };

    if (kioskData.debug && fullyKiosk.fully !== undefined) {
        data.fully_version = fullyKiosk.fully.getFullyVersion();
        data.fully_webview_version = fullyKiosk.fully.getWebviewVersion();
        data.fully_android_version = fullyKiosk.fully.getAndroidVersion();
        data.fully_screen_orientation = fullyKiosk.fully.getScreenOrientation();
        data.fully_screen_brightness = fullyKiosk.fully.getScreenBrightness();
    }

    return data;
}

function kioskClass(
    classOn: string | null = null,
    classOff: string | null = null,
): void {
    if (classOff) kioskContainer?.classList.remove(classOff);
    if (classOn) kioskContainer?.classList.add(classOn);
}

// Initialize Kiosk when the DOM is fully loaded
document.addEventListener("DOMContentLoaded", () => {
    init();
});

export {
    checkHistoryExists,
    cleanupFrames,
    clientData,
    kioskClass,
    releaseRequestLock,
    setRequestLock,
    sleepMode,
    startPolling,
    stopPolling,
    triggerNewAsset,
    videoHandler,
    weatherRotationPosition,
};
