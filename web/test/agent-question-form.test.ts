import { expect, test } from "bun:test";
import { parseAgentQuestionFields, agentQuestionAnswer } from "../src/lib/agent/question-fields";

test("form answers preserve question identity, selections and required validation", () => {
    const fields = parseAgentQuestionFields([
        { id: "style", title: "风格", type: "segmented", required: true, options: [{ label: "写实" }, { label: "动画" }], defaultValue: "写实" },
        { id: "notes", title: "补充", type: "textarea" },
    ]);
    expect(fields).toHaveLength(2);
    expect(agentQuestionAnswer("q-1", fields, {})).toBeNull();
    expect(JSON.parse(agentQuestionAnswer("q-1", fields, { style: "写实", notes: "夜景" })!)).toEqual({
        questionId: "q-1",
        answers: [
            { fieldId: "style", title: "风格", value: "写实" },
            { fieldId: "notes", title: "补充", value: "夜景" },
        ],
    });
    expect(
        parseAgentQuestionFields([
            { id: "duplicate", title: "a", type: "text" },
            { id: "duplicate", title: "b", type: "text" },
        ]),
    ).toEqual([]);
});
