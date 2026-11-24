import { useSyncExternalStore } from "react";

const REDUCED_MOTION_QUERY = "(prefers-reduced-motion: reduce)";
type DataConnection = EventTarget & { saveData?: boolean };

function dataConnection() {
    return (navigator as Navigator & { connection?: DataConnection }).connection;
}

function readFilmEnabled() {
    return !window.matchMedia(REDUCED_MOTION_QUERY).matches && !dataConnection()?.saveData;
}

function subscribeFilmPreference(onChange: () => void) {
    const motion = window.matchMedia(REDUCED_MOTION_QUERY);
    const connection = dataConnection();
    motion.addEventListener("change", onChange);
    connection?.addEventListener("change", onChange);
    return () => {
        motion.removeEventListener("change", onChange);
        connection?.removeEventListener("change", onChange);
    };
}

const serverFilmEnabled = () => false;

export function useCoverFilmEnabled() {
    return useSyncExternalStore(subscribeFilmPreference, readFilmEnabled, serverFilmEnabled);
}
