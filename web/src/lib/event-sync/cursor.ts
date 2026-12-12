/**
 * cursor 基座：直接 re-export lib/event-bus/cursor，不重写比较 / 合并语义。
 *
 * 后端 backend/internal/eventsync/cursor.go 与此处同源：
 * seq 优先、revision 次之、非法输入归零，续传永不倒退。
 */
export {
    compareCursor,
    cursorFromEnvelope,
    isAfterCursor,
    mergeCursorMax,
    normalizeCursor,
} from "../event-bus/cursor";
