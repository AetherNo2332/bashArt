export type SSEMessage = { id?: string; event: string; data: string };
export type SSEParser = {
    push(chunk: string): SSEMessage[];
    flush(): SSEMessage[];
    reset(): void;
};

type Frame = { event: string; data: string[]; id?: string };

function emptyFrame(): Frame {
    return { event: "message", data: [] };
}

/**
 * Incremental SSE parser for fetch streams. Line terminators (`\r\n`, `\n`
 * and lone `\r`) may straddle chunks; a frame is only emitted on a blank line.
 * `flush` dispatches an already complete frame at stream end and drops a
 * trailing line that never received a terminator.
 */
export function createSSEParser(): SSEParser {
    let buffer = "";
    let frame = emptyFrame();
    let output: SSEMessage[] = [];

    const dispatch = () => {
        const data = frame.data.join("\n");
        if (data) output.push({ event: frame.event, data, ...(frame.id ? { id: frame.id } : {}) });
        frame = emptyFrame();
    };

    const consumeLine = (line: string) => {
        if (!line) {
            dispatch();
            return;
        }
        if (line.startsWith(":")) return;
        const separator = line.indexOf(":");
        const field = separator >= 0 ? line.slice(0, separator) : line;
        let value = separator >= 0 ? line.slice(separator + 1) : "";
        if (value.startsWith(" ")) value = value.slice(1);
        if (field === "data") frame.data.push(value);
        else if (field === "event") frame.event = value || "message";
        else if (field === "id" && value) frame.id = value;
        // `retry` and unknown fields are recognized but intentionally ignored here.
    };

    /** Consume every terminated line; a final lone `\r` waits unless `final` is set. */
    const drain = (final: boolean) => {
        let start = 0;
        let cursor = 0;
        while (cursor < buffer.length) {
            const char = buffer[cursor];
            if (char === "\n") {
                consumeLine(buffer.slice(start, cursor));
                cursor += 1;
                start = cursor;
            } else if (char === "\r") {
                if (cursor + 1 >= buffer.length && !final) break;
                consumeLine(buffer.slice(start, cursor));
                cursor += buffer[cursor + 1] === "\n" ? 2 : 1;
                start = cursor;
            } else {
                cursor += 1;
            }
        }
        buffer = buffer.slice(start);
    };

    const collect = (): SSEMessage[] => {
        const messages = output;
        output = [];
        return messages;
    };

    return {
        push(chunk: string): SSEMessage[] {
            buffer += chunk;
            drain(false);
            return collect();
        },
        flush(): SSEMessage[] {
            drain(true);
            // Anything still buffered is an unterminated half line, not an event.
            buffer = "";
            dispatch();
            return collect();
        },
        reset(): void {
            buffer = "";
            frame = emptyFrame();
            output = [];
        },
    };
}
