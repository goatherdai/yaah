import type { SVGProps } from "react";
import {
  Activity,
  Archive,
  BookOpen,
  Brain,
  Calculator,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  CircleCheck,
  CircleX,
  ClipboardList,
  Command,
  Compass,
  Contact,
  Copy,
  Crown,
  Database,
  ExternalLink,
  Feather,
  FilePen,
  FilePlus,
  FileSearch,
  FileText,
  FlaskConical,
  Folder,
  FolderOpen,
  FolderPlus,
  GitBranch,
  Glasses,
  Globe,
  Handshake,
  HelpCircle,
  History,
  Hourglass,
  Info,
  Key,
  Library,
  Link,
  ListChecks,
  ListTree,
  Mail,
  Menu,
  Minus,
  Package,
  Pin,
  Plug,
  Plus,
  Radio,
  Rocket,
  RotateCw,
  ScrollText,
  Search,
  Send,
  Settings,
  ShieldCheck,
  Shrink,
  Sparkles,
  SquarePen,
  SquareTerminal,
  Trash2,
  Trees,
  Truck,
  Users,
  VenetianMask,
  Watch,
  Waves,
  Wrench,
  X,
  type LucideIcon,
} from "lucide-react";

export type IconName =
  | "archive"
  | "book-open"
  | "brain"
  | "branch"
  | "calculator"
  | "check"
  | "check-circle"
  | "chevron-down"
  | "chevron-left"
  | "chevron-right"
  | "clipboard-list"
  | "close"
  | "command"
  | "compass"
  | "contact"
  | "copy"
  | "crown"
  | "database"
  | "edit"
  | "external-link"
  | "feather"
  | "file-pen"
  | "file-plus"
  | "file-search"
  | "file-text"
  | "files"
  | "flask"
  | "folder"
  | "folder-open"
  | "folder-plus"
  | "glasses"
  | "globe"
  | "handshake"
  | "help-circle"
  | "history"
  | "hourglass"
  | "info"
  | "key"
  | "library"
  | "link"
  | "list-checks"
  | "list-tree"
  | "mail"
  | "masks"
  | "menu"
  | "minus"
  | "package"
  | "pin"
  | "plug"
  | "plus"
  | "radio"
  | "reload"
  | "rocket"
  | "scroll"
  | "search"
  | "send"
  | "settings"
  | "shield"
  | "shrink"
  | "sparkles"
  | "terminal"
  | "tool-case"
  | "trace"
  | "trash"
  | "trees"
  | "truck"
  | "users"
  | "watch"
  | "waves"
  | "wrench"
  | "x-circle";

const icons: Record<IconName, LucideIcon> = {
  archive: Archive,
  "book-open": BookOpen,
  brain: Brain,
  branch: GitBranch,
  calculator: Calculator,
  "chevron-left": ChevronLeft,
  "chevron-right": ChevronRight,
  "chevron-down": ChevronDown,
  check: Check,
  "check-circle": CircleCheck,
  "clipboard-list": ClipboardList,
  close: X,
  command: Command,
  compass: Compass,
  contact: Contact,
  copy: Copy,
  crown: Crown,
  database: Database,
  edit: SquarePen,
  "external-link": ExternalLink,
  feather: Feather,
  "file-pen": FilePen,
  "file-plus": FilePlus,
  "file-search": FileSearch,
  "file-text": FileText,
  files: FileText,
  flask: FlaskConical,
  folder: Folder,
  "folder-open": FolderOpen,
  "folder-plus": FolderPlus,
  glasses: Glasses,
  globe: Globe,
  handshake: Handshake,
  "help-circle": HelpCircle,
  history: History,
  hourglass: Hourglass,
  info: Info,
  key: Key,
  library: Library,
  link: Link,
  "list-checks": ListChecks,
  "list-tree": ListTree,
  mail: Mail,
  masks: VenetianMask,
  menu: Menu,
  minus: Minus,
  package: Package,
  pin: Pin,
  plug: Plug,
  plus: Plus,
  radio: Radio,
  reload: RotateCw,
  rocket: Rocket,
  scroll: ScrollText,
  search: Search,
  send: Send,
  settings: Settings,
  shield: ShieldCheck,
  shrink: Shrink,
  sparkles: Sparkles,
  terminal: SquareTerminal,
  "tool-case": Wrench,
  trace: Activity,
  trash: Trash2,
  trees: Trees,
  truck: Truck,
  users: Users,
  watch: Watch,
  waves: Waves,
  wrench: Wrench,
  "x-circle": CircleX,
};

interface IconProps extends Omit<SVGProps<SVGSVGElement>, "name"> {
  name: IconName;
  size?: number;
}

export function Icon({ name, size = 16, className = "", ...props }: IconProps) {
  const Component = icons[name];
  return <Component aria-hidden="true" className={className} size={size} strokeWidth={1.7} {...props} />;
}
