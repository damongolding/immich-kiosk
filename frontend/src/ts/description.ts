const SAVE_TIMEOUT_MS = 30000;

export function initDescriptionEditor(): void {
    // More Info is replaced by HTMX on every slide.
    document.addEventListener("click", (event) => {
        if (!(event.target instanceof Element)) return;

        const openButton = event.target.closest(".more-info--description-open");
        const dialog = openButton?.nextElementSibling;

        if (dialog instanceof HTMLDialogElement && !dialog.open) {
            openDescriptionEditor(dialog);
        }
    });

    // Prevent navigation clicks while editing a description.
    document.addEventListener("click", (event) => {
        if (
            event.target instanceof Element &&
            !event.target.closest(".more-info--description-editor") &&
            document.querySelector(".more-info--description-editor dialog[open]")
        ) {
            event.stopImmediatePropagation();
            event.preventDefault();
        }
    }, true);
}

function openDescriptionEditor(dialog: HTMLDialogElement): void {
    const textarea = dialog.querySelector("textarea");
    const saveButton = dialog.querySelector<HTMLButtonElement>(
        ".more-info--description-save",
    );
    const cancelButton = dialog.querySelector<HTMLButtonElement>(
        ".more-info--description-cancel",
    );
    const statusMessage = dialog.querySelector("[role='alert']");
    const assetID = dialog.dataset.id;

    if (!textarea || !saveButton || !cancelButton || !statusMessage || !assetID) {
        return;
    }

    textarea.value = dialog.dataset.original ?? "";
    statusMessage.textContent = "";
    saveButton.disabled = false;

    cancelButton.onclick = () => dialog.close();
    dialog.oncancel = (event) => {
        if (textarea.readOnly) event.preventDefault();
    };

    // Do not trigger Kiosk navigation when typing.
    dialog.onkeyup = (event) => event.stopPropagation();

    saveButton.onclick = async () => {
        if (saveButton.disabled) return;

        textarea.readOnly = cancelButton.disabled = saveButton.disabled = true;
        statusMessage.textContent = "";

        let conflict = false;
        const controller = new AbortController();
        const timeoutID = setTimeout(() => controller.abort(), SAVE_TIMEOUT_MS);
        const { user, device, original, token } = dialog.dataset;

        try {
            const headers = new Headers({
                "Content-Type": "application/json",
                "X-Kiosk-Edit": token ?? "",
            });

            const authSecret = document.querySelector<HTMLInputElement>(
                '#kiosk-params [name="authsecret"], #kiosk-params [name="password"]',
            );

            if (authSecret?.value) {
                headers.set("X-Api-Key", authSecret.value);
            }

            const response = await fetch("/asset/description", {
                method: "POST",
                mode: "same-origin",
                redirect: "error",
                headers,
                signal: controller.signal,
                body: JSON.stringify({
                    id: assetID,
                    user,
                    device,
                    original,
                    description: textarea.value,
                }),
            });

            if (!response.ok && response.status !== 409) throw new Error();

            const description: unknown = await response.json();
            if (typeof description !== "string") throw new Error();

            updateDescriptionDisplay(assetID, description);

            if (response.status === 409) {
                conflict = true;
                statusMessage.textContent = dialog.dataset.conflict ?? "";
                return;
            }

            dialog.close();
        } catch {
            statusMessage.textContent = dialog.dataset.error ?? "";
        } finally {
            clearTimeout(timeoutID);
            cancelButton.disabled = textarea.readOnly = false;
            saveButton.disabled = conflict;
        }
    };

    dialog.showModal();
    textarea.focus();
}

function updateDescriptionDisplay(assetID: string, description: string): void {
    document.querySelectorAll<HTMLElement>("[data-caption-for]").forEach((caption) => {
        if (caption.dataset.captionFor !== assetID) return;

        const text = caption.querySelector("small");
        if (!text) return;

        text.textContent = description;
        caption.hidden = !description;
    });

    document.querySelectorAll<HTMLDialogElement>(
        ".more-info--description-editor dialog",
    ).forEach((dialog) => {
        if (dialog.dataset.id === assetID) {
            dialog.dataset.original = description;
        }
    });
}
