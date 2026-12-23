import {useEffect, useState} from 'react';
import {GetState} from '../../bindings/app/app';
import {Events} from '@wailsio/runtime';
import type {State as State_} from '../../bindings/app/backend/models';

export type AppState = State_;

// Subscribes to the Go backend's "state" event (emitted on every change) and
// keeps one source-of-truth snapshot in React state, mirroring how AppModel's
// @Published properties drive SwiftUI.
export function useAppState(): AppState | null {
    const [state, setState] = useState<AppState | null>(null);

    useEffect(() => {
        GetState().then(setState);
        const off = Events.On('state', (e) => setState(e.data as AppState));
        return () => off();
    }, []);

    return state;
}
