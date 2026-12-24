import {
  Camera,
  Cpu,
  Gamepad2,
  Laptop,
  Printer,
  Router,
  Server,
  Smartphone,
  Speaker,
  Tv,
} from 'lucide-react'

const TYPE_LABELS: Record<string, string> = {
  apple: 'Apple Device',
  phone: 'Phone / Tablet',
  computer: 'Computer',
  tv: 'Smart TV / Media',
  gaming: 'Gaming Console',
  audio: 'Audio / Speaker',
  camera: 'Camera / Doorbell',
  iot: 'Smart Home / IoT',
  network: 'Network Gear',
  server: 'Server / NAS',
  printer: 'Printer',
}

export function deviceTypeLabel(type?: string): string {
  if (!type) return ''
  return TYPE_LABELS[type] ?? type
}

export default function DeviceIcon({
  type,
  size = 15,
  className = '',
}: {
  type?: string
  size?: number
  className?: string
}) {
  switch (type) {
    case 'phone':
      return <Smartphone size={size} className={className} />
    case 'tv':
      return <Tv size={size} className={className} />
    case 'gaming':
      return <Gamepad2 size={size} className={className} />
    case 'audio':
      return <Speaker size={size} className={className} />
    case 'camera':
      return <Camera size={size} className={className} />
    case 'iot':
      return <Cpu size={size} className={className} />
    case 'network':
      return <Router size={size} className={className} />
    case 'server':
      return <Server size={size} className={className} />
    case 'printer':
      return <Printer size={size} className={className} />
    case 'computer':
    case 'apple':
    default:
      return <Laptop size={size} className={className} />
  }
}
