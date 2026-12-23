interface SwitchProps {
    checked: boolean;
    onChange: (checked: boolean) => void;
    disabled?: boolean;
    tint?: 'allow' | 'accent';
    'aria-label'?: string;
}

// A pill toggle switch, matching the native macOS app's ModernSwitchStyle —
// used in place of bare <input type="checkbox"> wherever the native app uses
// a Toggle (hero protection switch, DNS routing switch).
export default function Switch({checked, onChange, disabled, tint = 'allow', 'aria-label': ariaLabel}: SwitchProps) {
    return (
        <button
            type="button"
            role="switch"
            aria-checked={checked}
            aria-label={ariaLabel}
            disabled={disabled}
            className={`switch switch-${tint} ${checked ? 'switch-on' : ''}`}
            onClick={() => !disabled && onChange(!checked)}
        >
            <span className="switch-thumb" />
        </button>
    );
}
