import type { SVGProps } from "react";
import {
  Activity,
  Archive,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Command,
  ExternalLink,
  FileText,
  Folder,
  GitBranch,
  Globe,
  History,
  Info,
  Menu,
  Minus,
  Pin,
  Plus,
  RotateCw,
  Search,
  Send,
  Settings,
  ShieldCheck,
  Sparkles,
  SquarePen,
  SquareTerminal,
  X,
  type LucideIcon,
} from "lucide-react";

export type IconName =
  | "archive"
  | "branch"
  | "check"
  | "chevron-down"
  | "chevron-left"
  | "chevron-right"
  | "close"
  | "command"
  | "edit"
  | "external-link"
  | "files"
  | "folder"
  | "globe"
  | "history"
  | "info"
  | "menu"
  | "minus"
  | "pin"
  | "plus"
  | "reload"
  | "search"
  | "send"
  | "settings"
  | "shield"
  | "sparkles"
  | "terminal"
  | "trace";

const icons: Record<IconName, LucideIcon> = {
  archive: Archive,
  branch: GitBranch,
  "chevron-left": ChevronLeft,
  "chevron-right": ChevronRight,
  "chevron-down": ChevronDown,
  check: Check,
  close: X,
  command: Command,
  edit: SquarePen,
  "external-link": ExternalLink,
  files: FileText,
  folder: Folder,
  globe: Globe,
  history: History,
  info: Info,
  menu: Menu,
  minus: Minus,
  pin: Pin,
  plus: Plus,
  reload: RotateCw,
  search: Search,
  send: Send,
  settings: Settings,
  shield: ShieldCheck,
  sparkles: Sparkles,
  terminal: SquareTerminal,
  trace: Activity,
};

interface IconProps extends Omit<SVGProps<SVGSVGElement>, "name"> {
  name: IconName;
  size?: number;
}

export function Icon({ name, size = 16, className = "", ...props }: IconProps) {
  const Component = icons[name];
  return <Component aria-hidden="true" className={className} size={size} strokeWidth={1.7} {...props} />;
}
