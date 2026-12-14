import {
  TerminalSquare,
  MessageSquare,
  Key,
  Image as ImageIcon,
  CheckSquare,
  CreditCard,
  Receipt,
  Layers,
  Tag,
  Users,
  Settings,
  CircleUser,
  Trophy,
  FileText,
  Activity,
  Building2,
  Megaphone,
  Search,
  SlidersHorizontal,
  SquarePlay,
  ChartLine,
  LayoutGrid,
  AlignLeft,
  File,
  Locate,
  ShieldCheck,
  TrendingUp,
  Code2,
} from 'lucide-react';
import React from 'react';

// 获取侧边栏 Lucide 图标组件
export function getLucideIcon(
  key: string,
  selected = false,
): React.ReactElement {
  const size = 16;
  const strokeWidth = 1.5; // brand/console.md: 1.5px strokes
  const iconColor = 'currentColor';
  const commonProps = {
    size,
    strokeWidth,
    className: `transition-colors duration-200 ${selected ? 'opacity-100' : ''}`,
  };

  switch (key) {
    /* The workspace and account rows follow the F1 boards. */
    case 'detail':
      return <ChartLine {...commonProps} color={iconColor} />;
    case 'playground':
      return <TerminalSquare {...commonProps} color={iconColor} />;
    case 'chat':
      return <MessageSquare {...commonProps} color={iconColor} />;
    case 'token':
      return <Key {...commonProps} color={iconColor} />;
    case 'files':
      return <FileText {...commonProps} color={iconColor} />;
    case 'image':
      return <ImageIcon {...commonProps} color={iconColor} />;
    case 'log':
    case 'usage':
      return <AlignLeft {...commonProps} color={iconColor} />;
    case 'docs':
      return <File {...commonProps} color={iconColor} />;
    case 'model_ranking':
      return <Trophy {...commonProps} color={iconColor} />;
    case 'developer':
      return <Code2 {...commonProps} color={iconColor} />;
    case 'tasks':
      return <SquarePlay {...commonProps} color={iconColor} />;
    case 'task':
      return <CheckSquare {...commonProps} color={iconColor} />;
    case 'topup':
    case 'wallet':
      return <CreditCard {...commonProps} color={iconColor} />;
    case 'billing':
      return <Receipt {...commonProps} color={iconColor} />;
    case 'channel':
      return <Layers {...commonProps} color={iconColor} />;
    /* 'user' is the admin 用户 page (organizations). It sits in the same column
       as 个人设置, so it needs its own glyph rather than a second portrait. */
    case 'user':
      return <Building2 {...commonProps} color={iconColor} />;
    case 'personal':
      return <Locate {...commonProps} color={iconColor} />;
    case 'model_market':
      return <LayoutGrid {...commonProps} color={iconColor} />;
    /* 模型运营 is the control layer over the same objects the workspace 模型 page
       displays — same family of icon, different weight. */
    case 'models':
    case 'model_ops':
      return <Layers {...commonProps} color={iconColor} />;
    case 'pricing':
      return <Tag {...commonProps} color={iconColor} />;
    case 'setting':
      return <Settings {...commonProps} color={iconColor} />;
    case 'audit':
      return <ShieldCheck {...commonProps} color={iconColor} />;
    case 'search':
      return <Search {...commonProps} color={iconColor} />;
    case 'channel_health':
      return <Activity {...commonProps} color={iconColor} />;
    case 'project_members':
      return <Users {...commonProps} color={iconColor} />;
    case 'project_settings':
      return <SlidersHorizontal {...commonProps} color={iconColor} />;
    case 'status':
    case 'announcements':
      return <Megaphone {...commonProps} color={iconColor} />;
    case 'trending':
      return <TrendingUp {...commonProps} color={iconColor} />;
    default:
      return <CircleUser {...commonProps} color={iconColor} />;
  }
}
