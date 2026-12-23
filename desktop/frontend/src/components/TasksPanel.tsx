import type { ACPPlanEntry } from "../types/acp";
import { Icon } from "./Icon";
import { Card } from "./ui/Card";
import { SectionHeader } from "./ui/SectionHeader";

// Status and priority marks mirror internal/tui/components/todo/todo.go so
// the desktop Tasks panel matches the TUI right-side todo pane.
function statusMark(status?: string): string {
  switch (status) {
    case "completed":
      return "✅";
    case "in_progress":
      return "🔄";
    case "pending":
      return "⏳";
    case "cancelled":
      return "❌";
    default:
      return "☐";
  }
}

function priorityMark(priority?: string): string {
  switch (priority) {
    case "high":
      return "🔴";
    case "medium":
      return "🟡";
    case "low":
      return "🟢";
    default:
      return "";
  }
}

export function TasksPanel({ todos }: { todos: ACPPlanEntry[] }) {
  return (
    <div className="min-h-0 flex-1 overflow-y-auto p-3" data-testid="tasks-panel">
      <Card as="section" shade={50} radius="xl" className="p-3.5">
        <SectionHeader as="h3" tone="muted" className="mb-3 flex items-center gap-2">
          <Icon name="list-checks" size={14} className="text-status-info" />
          Tasks
        </SectionHeader>
        {todos.length === 0 ? (
          <p className="text-xs leading-5 text-fg-faint">No tasks.</p>
        ) : (
          <ul className="space-y-2">
            {todos.map((entry, i) => (
              <li key={i} className="flex items-start gap-2 text-xs leading-5">
                <span aria-hidden="true" className="shrink-0">
                  {statusMark(entry.status)}
                </span>
                {entry.priority && (
                  <span aria-hidden="true" className="shrink-0">
                    {priorityMark(entry.priority)}
                  </span>
                )}
                <span className="min-w-0 break-words text-surround-fg">{entry.content}</span>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  );
}
