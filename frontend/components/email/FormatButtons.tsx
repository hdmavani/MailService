"use client";

import { Bold, Italic, Link as LinkIcon, List, Underline } from "lucide-react";
import { Button } from "@/components/ui/Button";

const commands = [
    ["bold", Bold, "Bold"],
    ["italic", Italic, "Italic"],
    ["underline", Underline, "Underline"],
    ["insertUnorderedList", List, "Bulleted list"],
] as const;

// Formatting for a contentEditable editor. Buttons act on mousedown and cancel
// it, so the editor keeps its selection while they're pressed.
export function FormatButtons({ editor }: { editor: React.RefObject<HTMLElement | null> }) {
    const run = (command: string, value?: string) => {
        document.execCommand(command, false, value);
        editor.current?.focus();
    };

    const insertLink = () => {
        const url = prompt("Link URL");
        if (url && /^(https?:|mailto:)/i.test(url)) run("createLink", url);
    };

    return (
        <div className="flex items-center">
            {commands.map(([command, Icon, label]) => (
                <Button
                    key={command}
                    variant="ghost"
                    size="icon-sm"
                    title={label}
                    aria-label={label}
                    onMouseDown={(e) => {
                        e.preventDefault();
                        run(command);
                    }}
                >
                    <Icon />
                </Button>
            ))}
            <Button
                variant="ghost"
                size="icon-sm"
                title="Insert link"
                aria-label="Insert link"
                onMouseDown={(e) => {
                    e.preventDefault();
                    insertLink();
                }}
            >
                <LinkIcon />
            </Button>
        </div>
    );
}
