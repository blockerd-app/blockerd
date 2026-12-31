import type { ComponentType } from 'react'
import type { LicenseStatus } from './api'

export interface ThreatIntelProps {
  license?: LicenseStatus
  admin: boolean
  onOpenLicenseModal: () => void
}

export interface SSOProps {
  license?: LicenseStatus
  onOpenLicenseModal?: () => void
}

export interface MCPProps {
  license?: LicenseStatus
  onOpenLicenseModal?: () => void
}

export interface LicenseModalProps {
  isOpen: boolean
  onClose: () => void
  license?: LicenseStatus
  admin: boolean
}

export interface DomainExplainModalProps {
  domain: string | null
  qtype?: string
  onClose: () => void
  license?: LicenseStatus
  admin: boolean
  onOpenUpgrade: () => void
}

export interface ProExtension {
  proEnabled: boolean
  ThreatIntel: ComponentType<ThreatIntelProps> | null
  SSO: ComponentType<SSOProps> | null
  MCP: ComponentType<MCPProps> | null
  LicenseModal: ComponentType<LicenseModalProps> | null
  DomainExplainModal: ComponentType<DomainExplainModalProps> | null
}
