import { Composer, Transcript } from "@media/platform-ui-sdk";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const labels = {
  input: "Message",
  placeholder: "Write",
  send: "Send",
  stop: "Stop",
  stopping: "Stopping",
};
describe("shared chat components", () => {
  it("keeps controlled input when submission is rejected and does not send IME Enter", async () => {
    const submit = vi.fn(async () => false);
    const change = vi.fn();
    render(
      <Composer
        value="draft"
        onChange={change}
        onSubmit={submit}
        onInterrupt={vi.fn()}
        labels={labels}
      />,
    );
    fireEvent.keyDown(screen.getByRole("textbox"), {
      key: "Enter",
      isComposing: true,
    });
    expect(submit).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    await waitFor(() => expect(submit).toHaveBeenCalledWith("draft"));
    expect((screen.getByRole("textbox") as HTMLTextAreaElement).value).toBe(
      "draft",
    );
    expect(change).not.toHaveBeenCalled();
  });
  it("renders structured tools without executing HTML or displaying private arguments", () => {
    render(
      <Transcript
        messages={[
          {
            id: "m",
            turn_id: "t",
            role: "tool",
            content_json: JSON.stringify({
              content: [
                {
                  type: "tool_call",
                  name: "Read file",
                  arguments: "private-secret",
                },
                { type: "tool_result", output: "<script>evil()</script>" },
              ],
            }),
            sequence: 1,
            created_at: 1,
          },
        ]}
        labels={{
          user: "User",
          assistant: "Assistant",
          tool: "Tool",
          toolCall: "Call",
          toolResult: "Result",
        }}
      />,
    );
    expect(screen.getByText("Read file")).toBeTruthy();
    expect(screen.getByText("<script>evil()</script>")).toBeTruthy();
    expect(document.querySelector("script")).toBeNull();
    expect(screen.queryByText("private-secret")).toBeNull();
  });
});

it('handles unknown content fields as data without crashing the transcript',()=>{
 render(<Transcript messages={[{id:'unknown',turn_id:'t',role:'tool',content_json:JSON.stringify({content:[{type:'tool_call',name:{private:'value'},output:{bad:true}},{type:'text',text:'Safe fallback text'}]}),sequence:1,created_at:1}]} labels={{user:'User',assistant:'Assistant',tool:'Tool',toolCall:'Call',toolResult:'Result'}}/>);
 expect(screen.getByText('Call')).toBeTruthy();expect(screen.getByText('Safe fallback text')).toBeTruthy();
});
