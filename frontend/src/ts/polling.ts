import htmx from "htmx.org";
import { hideAssetOverlay } from "./menu";
import { getMuteState, unmute } from "./mute";
import { storageUtils } from "./storage";

/**
 * Represents a source for progress tracking, either an image or video
 */
interface ProgressSource {
    type: "image" | "video";
    startTime?: number;
    duration?: number;
    element?: HTMLVideoElement;
}

const TRIGGER_RETRY_MS = 2000;

class PollingController {
    private static instance: PollingController;

    private animationFrameId: number | null = null;
    private progressBarElement: HTMLElement | null = null;
    private lastPollTime: number | null = null;
    private pausedTime: number | null = null;
    private isPaused: boolean = false;
    // True only for pauses the user asked for, not the pause held while an
    // asset request is in flight.
    private pausedByUser: boolean = false;
    // Number of user pauses so far, so callers can tell whether the user
    // paused since a given moment.
    private userPauseCount: number = 0;
    private pollInterval: number = 0;
    private kioskElement: HTMLElement | null = null;
    private menuElement: HTMLElement | null = null;
    private currentProgressSource: ProgressSource | null = null;
    private video: HTMLVideoElement | null = null;
    private playTimeout!: number | null;
    // True while a video is waiting for the user to resume before it starts.
    private videoStartPending: boolean = false;
    private videoPlaybackStart: number = 0;
    private videoPlaybackEnd: number | null = null;
    private triggerRetryTimeout: number | null = null;

    private constructor() {
        // Private constructor to enforce singleton pattern
    }

    /**
     * Returns the singleton instance of PollingController
     */
    public static getInstance(): PollingController {
        if (!PollingController.instance) {
            PollingController.instance = new PollingController();
        }
        return PollingController.instance;
    }

    /**
     * Initializes the polling controller with required parameters
     * @param interval - The polling interval in milliseconds
     * @param kiosk - The kiosk element to control
     * @param menu - The menu element to control
     */
    init(
        interval: number,
        kiosk: HTMLElement | null,
        menu: HTMLElement | null,
    ) {
        if (!interval || !kiosk) {
            throw new Error("PollingController: Missing required parameters");
        }
        this.pollInterval = interval;
        this.kioskElement = kiosk;
        this.menuElement = menu;
        this.progressBarElement = htmx.find(
            ".progress--bar",
        ) as HTMLElement | null;
    }

    /**
     * Updates the progress bar based on current time and source type
     * @param timestamp - Current timestamp from requestAnimationFrame
     */
    private updateProgress = (timestamp: number) => {
        if (!this.currentProgressSource) return;

        if (this.pausedTime !== null) {
            if (this.lastPollTime !== null) {
                this.lastPollTime += timestamp - this.pausedTime;
            }
            this.pausedTime = null;
        }

        let progress: number;

        if (this.currentProgressSource.type === "video") {
            if (!this.currentProgressSource.element) return;
            const video = this.currentProgressSource.element;
            if (this.videoPlaybackEnd !== null) {
                if (this.checkPlaybackEnd()) return;
                progress = Math.max(
                    (video.currentTime - this.videoPlaybackStart) /
                        (this.videoPlaybackEnd - this.videoPlaybackStart),
                    0,
                );
            } else {
                progress = video.currentTime / video.duration;
            }
        } else {
            let elapsed = timestamp;
            if (this.lastPollTime !== null) {
                elapsed -= this.lastPollTime;
            }
            progress = Math.min(elapsed / this.pollInterval, 1);

            if (elapsed >= this.pollInterval) {
                this.triggerNewAsset();
                return;
            }
        }

        if (this.progressBarElement) {
            this.progressBarElement.style.transform = `scaleX(${progress}) translateZ(0)`;
        }

        this.animationFrameId = requestAnimationFrame(this.updateProgress);
    };

    triggerNewAsset = () => {
        this.stopPolling();
        this.lastPollTime = performance.now();
        this.scheduleTriggerRetry();
        htmx.trigger(this.kioskElement as HTMLElement, "kiosk-new-asset");
    };

    // Retry if the trigger was dropped or cancelled
    private scheduleTriggerRetry = () => {
        this.clearTriggerRetry();
        this.triggerRetryTimeout = window.setTimeout(() => {
            this.triggerRetryTimeout = null;
            if (this.animationFrameId !== null || this.pausedByUser) return;
            console.warn("New asset request did not start, retrying");
            this.triggerNewAsset();
        }, TRIGGER_RETRY_MS);
    };

    private clearTriggerRetry = () => {
        if (this.triggerRetryTimeout !== null) {
            clearTimeout(this.triggerRetryTimeout);
            this.triggerRetryTimeout = null;
        }
    };

    assetRequestStarted = () => {
        this.clearTriggerRetry();
    };

    /**
     * Handles video end event
     */
    private videoEndedHandler = () => {
        this.videoCleanup();
        this.triggerNewAsset();
    };

    /**
     * Starts the polling process
     */
    startPolling = () => {
        this.progressBarElement?.classList.remove("progress--bar-paused");
        this.menuElement?.classList.add("navigation-hidden");
        this.lastPollTime = performance.now();
        this.pausedTime = null;

        this.currentProgressSource = {
            type: "image",
            startTime: this.lastPollTime,
            duration: this.pollInterval,
        };

        this.animationFrameId = requestAnimationFrame(this.updateProgress);
        document.body.classList.remove("polling-paused");
        hideAssetOverlay();
        this.isPaused = false;
        this.pausedByUser = false;
    };

    /**
     * Pauses the polling process
     * @param showMenu - Whether to show the menu when pausing
     */
    pausePolling = (showMenu: boolean = true) => {
        const alreadyPaused = this.isPaused && this.animationFrameId === null;

        // A user pause still applies when polling is paused for a request.
        if (alreadyPaused && (!showMenu || this.pausedByUser)) return;

        if (!alreadyPaused) {
            if (this.animationFrameId !== null) {
                cancelAnimationFrame(this.animationFrameId);
                this.animationFrameId = null;
            }

            this.pausedTime = performance.now();

            if (this.currentProgressSource?.type === "video" && this.video) {
                this.video.pause();
            }

            this.progressBarElement?.classList.add("progress--bar-paused");
        }

        if (showMenu) {
            this.menuElement?.classList.remove("navigation-hidden");
            document.body.classList.add("polling-paused");
            this.pausedByUser = true;
            this.userPauseCount += 1;
        }

        this.isPaused = true;
    };

    /**
     * Resumes the polling process
     * @param hideOverlay - Whether to hide the overlay when resuming
     */
    resumePolling = (hideOverlay: boolean = false) => {
        if (!this.isPaused || this.animationFrameId !== null) return;

        if (this.currentProgressSource?.type === "video" && this.video) {
            if (this.videoStartPending) {
                this.startVideoPlayback();
            } else {
                this.video.play().catch((error) => {
                    console.error("Video playback error on resume:", error);
                    this.handleVideoError(error);
                });
            }
        } else {
            this.currentProgressSource = {
                type: "image",
                startTime: performance.now(),
                duration: this.pollInterval,
            };
        }

        this.animationFrameId = requestAnimationFrame(this.updateProgress);
        this.progressBarElement?.classList.remove("progress--bar-paused");
        this.menuElement?.classList.add("navigation-hidden");
        document.body.classList.remove("polling-paused");

        if (hideOverlay) hideAssetOverlay();
        this.isPaused = false;
        this.pausedByUser = false;
    };

    handleVideoError = (e: Event) => {
        console.error("Video playback error:", e);
        this.videoCleanup();
        this.triggerNewAsset();
    };

    // Function to clear timeout when video starts playing
    handlePlayStart = () => {
        const listener = () => {
            if (this.playTimeout) {
                clearTimeout(this.playTimeout);
            }
            this.video?.removeEventListener("playing", listener);
        };
        return listener;
    };

    muteVideo = () => {
        if (!this.video) return;
        this.video.muted = true;
    };

    unmuteVideo = () => {
        if (!this.video) return;
        this.video.muted = false;
    };

    /**
     * Handles video playback
     * @param id - The ID of the video element to handle
     */
    videoHandler = (id: string) => {
        if (!id) {
            console.error("No video ID provided");
            this.triggerNewAsset();
            return;
        }

        this.video = document.getElementById(id) as HTMLVideoElement;
        if (!this.video) {
            console.error("Video element not found");
            return;
        }

        if (navigator.userActivation?.hasBeenActive && localStorage) {
            const kioskVideoIsMuted =
                storageUtils.get<boolean>("kioskVideoIsMuted");
            if (kioskVideoIsMuted !== null && !kioskVideoIsMuted) {
                unmute();
            }
        } else {
            this.video.muted = getMuteState();
        }

        this.video.addEventListener("error", this.handleVideoError, {
            once: true,
        });
        this.video.addEventListener("ended", this.videoEndedHandler, {
            once: true,
        });

        this.setupPlaybackLimit(this.video);

        this.lastPollTime = performance.now();

        this.currentProgressSource = {
            type: "video",
            element: this.video,
        };

        // A user pause made while this slide was loading holds: the video
        // starts when the user resumes. pause() also stops the autoplay
        // attribute starting it.
        if (this.pausedByUser) {
            this.video.pause();
            this.videoStartPending = true;
            return;
        }

        this.progressBarElement?.classList.remove("progress--bar-paused");
        this.menuElement?.classList.add("navigation-hidden");
        this.pausedTime = null;

        this.startVideoPlayback();

        this.animationFrameId = requestAnimationFrame(this.updateProgress);
        document.body.classList.remove("polling-paused");
        hideAssetOverlay();

        this.isPaused = false;
        this.pausedByUser = false;
    };

    /**
     * Starts playing the current video, with a timeout that moves on if it
     * does not start. Does not schedule progress updates.
     */
    private startVideoPlayback = () => {
        this.videoStartPending = false;

        if (!this.video) return;

        // Setup timeout to check if video starts playing
        this.playTimeout = setTimeout(() => {
            if (
                this.video &&
                (this.video.paused || this.video.currentTime === 0)
            ) {
                console.error(
                    "Video failed to start playing within timeout period",
                );
                this.handleVideoTimeout();
            }
        }, 5000); // 5 seconds timeout

        // Add listener for when video starts playing
        this.video.addEventListener("playing", this.handlePlayStart(), {
            once: true,
        });

        if (this.video.paused) {
            this.video.play().catch((error) => {
                console.error("Video playback error:", error);
                if (this.playTimeout) {
                    clearTimeout(this.playTimeout);
                }
                this.handleVideoError(error);
            });
        }
    };

    /**
     * Limits playback to the window set by data-playback-start and
     * data-playback-end
     */
    private setupPlaybackLimit = (video: HTMLVideoElement) => {
        const start = Number(video.dataset.playbackStart);
        const end = Number(video.dataset.playbackEnd);
        const limited = Number.isFinite(start) && end > start;

        this.videoPlaybackStart = limited ? start : 0;
        this.videoPlaybackEnd = limited ? end : null;

        // Animation frames stop in background tabs; timeupdate does not.
        if (limited) {
            video.addEventListener("timeupdate", this.checkPlaybackEnd);
        }
    };

    /**
     * Moves on once a limited video reaches its end point
     */
    private checkPlaybackEnd = (): boolean => {
        if (
            !this.video ||
            this.pausedByUser ||
            this.videoPlaybackEnd === null ||
            this.video.currentTime < this.videoPlaybackEnd
        ) {
            return false;
        }
        this.videoEndedHandler();
        return true;
    };

    private handleVideoTimeout = () => {
        console.error("Video playback timeout");

        // Cleanup current video
        this.videoCleanup();

        // Move to next asset
        this.triggerNewAsset();
    };

    /**
     * Cleans up video resources
     */
    private videoCleanup = () => {
        this.video?.removeEventListener("ended", this.videoEndedHandler);
        this.video?.removeEventListener("error", this.handleVideoError);
        this.video?.removeEventListener("timeupdate", this.checkPlaybackEnd);

        if (this.playTimeout) {
            clearTimeout(this.playTimeout);
            this.playTimeout = null;
        }

        this.progressBarElement?.classList.add("progress--bar-paused");

        this.video?.pause();
        this.video = null;
        this.videoStartPending = false;
        this.videoPlaybackStart = 0;
        this.videoPlaybackEnd = null;

        this.currentProgressSource = null;

        if (this.animationFrameId) {
            cancelAnimationFrame(this.animationFrameId);
            this.animationFrameId = null;
        }
    };

    /**
     * Stops the polling process
     */
    stopPolling = () => {
        if (this.isPaused && this.animationFrameId === null) return;

        if (this.animationFrameId !== null) {
            cancelAnimationFrame(this.animationFrameId);
            this.animationFrameId = null;
        }

        this.progressBarElement?.classList.add("progress--bar-paused");
    };

    /**
     * Toggles between polling states
     * @param hideOverlay - Whether to hide overlay when resuming
     */
    togglePolling = (hideOverlay: boolean = false) => {
        this.pausedByUser
            ? this.resumePolling(hideOverlay)
            : this.pausePolling();
    };

    /**
     * Returns whether polling is paused by the user, as opposed to paused
     * while an asset request is in flight
     */
    isPausedByUser = () => this.pausedByUser;

    /**
     * Points progress at a newly displayed image without resuming, so a later
     * resume times the new image for the full interval instead of carrying
     * on with the previous asset (e.g. its video).
     */
    resetProgressWhilePaused = () => {
        if (this.currentProgressSource?.type === "video") {
            this.videoCleanup();
        }

        const now = performance.now();
        this.lastPollTime = now;
        this.pausedTime = now;

        this.currentProgressSource = {
            type: "image",
            startTime: now,
            duration: this.pollInterval,
        };
    };

    /**
     * Returns the number of user pauses so far
     */
    getUserPauseCount = () => this.userPauseCount;

    /**
     * Advances to the next asset
     */
    nextAsset = () => {
        this.triggerNewAsset();
    };
}

const pollingController = PollingController.getInstance();

export const initPolling = (
    interval: number,
    kiosk: HTMLElement | null,
    menu: HTMLElement | null,
) => pollingController.init(interval, kiosk, menu);

export const startPolling = () => pollingController.startPolling();
export const pausePolling = (showMenu?: boolean) =>
    pollingController.pausePolling(showMenu);
export const stopPolling = () => pollingController.stopPolling();
export const nextAsset = () => pollingController.nextAsset();
export const resumePolling = (hideOverlay?: boolean) =>
    pollingController.resumePolling(hideOverlay);
export const togglePolling = (hideOverlay?: boolean) =>
    pollingController.togglePolling(hideOverlay);
export const isPollingPausedByUser = () => pollingController.isPausedByUser();
export const getUserPauseCount = () => pollingController.getUserPauseCount();
export const resetProgressWhilePaused = () =>
    pollingController.resetProgressWhilePaused();
export const videoHandler = (id: string) => pollingController.videoHandler(id);
export const muteVideo = () => pollingController.muteVideo();
export const unmuteVideo = () => pollingController.unmuteVideo();
export const triggerNewAsset = () => pollingController.triggerNewAsset();
export const assetRequestStarted = () =>
    pollingController.assetRequestStarted();
