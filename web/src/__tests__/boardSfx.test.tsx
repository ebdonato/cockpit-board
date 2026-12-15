import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  MockWS,
  makeRace,
  makeRoom,
  renderBoardWithFakeAudio,
} from './fixtures/boardTestHarness';

describe('BoardApp — efeitos sonoros de movimento e acidentes (#52)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    window.localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('plays engine cue scaled by gear on car_moved and appends brake cue when useBrake is true', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];
    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 1,
            useBrake: false,
            direction: 3,
            steps: 1,
            from: { q: 5, r: -11 },
            to: { q: 5, r: -10 },
            path: [{ q: 5, r: -10 }],
            outcome: 'track',
          },
        ],
      });
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-2',
            gear: 5,
            useBrake: true,
            direction: 3,
            steps: 4,
            from: { q: 6, r: -9 },
            to: { q: 6, r: -5 },
            path: [{ q: 6, r: -8 }, { q: 6, r: -7 }, { q: 6, r: -6 }, { q: 6, r: -5 }],
            outcome: 'track',
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(3);
    expect(fakeAudio.cueCalls[0].cue).toBe('engine');
    expect(fakeAudio.cueCalls[0].options?.intensity).toBeCloseTo(1 / 6);

    expect(fakeAudio.cueCalls[1].cue).toBe('engine');
    expect(fakeAudio.cueCalls[1].options?.intensity).toBeCloseTo(5 / 6);
    expect(fakeAudio.cueCalls[1].options?.intensity).toBeGreaterThan(
      fakeAudio.cueCalls[0].options!.intensity!,
    );

    expect(fakeAudio.cueCalls[2]).toEqual({ cue: 'brake' });

    unmount();
  });

  it('plays collision variants, gravel, oil_spin, and lap_complete in event order', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'collision',
            pilotId: 'pilot-1',
            targetPilotId: 'pilot-2',
            highSpeed: false,
            triggeredRestart: false,
          },
          {
            type: 'collision',
            pilotId: 'pilot-2',
            targetPilotId: 'pilot-1',
            highSpeed: true,
            triggeredRestart: false,
          },
          {
            type: 'gravel_trap',
            pilotId: 'pilot-1',
            highSpeed: true,
            gravelExitHex: { q: 5, r: -10 },
            gravelDir: 3,
          },
          {
            type: 'oil_spin',
            pilotId: 'pilot-2',
            to: { q: 6, r: -8 },
          },
          {
            type: 'lap_completed',
            pilotId: 'pilot-1',
            lap: 2,
            totalLaps: 7,
            tiresWearDelta: 0,
            finishedRace: false,
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'collision', options: { variant: 'low' } },
      { cue: 'collision', options: { variant: 'high' } },
      { cue: 'gravel' },
      { cue: 'oil_spin' },
      { cue: 'lap_complete' },
    ]);

    unmount();
  });

  it('produces zero cues for snapshot, resync, undo_applied/save_loaded, and no-effect events', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'snapshot',
        room: makeRoom(2),
      });
      ws.receive({
        type: 'resync',
        currentSeq: 3,
        oldestSeq: 1,
        truncated: false,
        transitions: [],
        room: makeRoom(3),
      });
      ws.receive({
        type: 'state_update',
        seq: 4,
        room: makeRoom(4),
        events: [
          {
            type: 'car_moved',
            pilotId: 'pilot-1',
            gear: 4,
            direction: 3,
            steps: 4,
            from: { q: 5, r: -11 },
            to: { q: 5, r: -7 },
            path: [{ q: 5, r: -10 }, { q: 5, r: -9 }, { q: 5, r: -8 }, { q: 5, r: -7 }],
            outcome: 'track',
          },
          {
            type: 'undo_applied',
            revertedSeq: 3,
            undoDepth: 0,
            revertedEventsCount: 1,
          },
        ],
      });
      ws.receive({
        type: 'state_update',
        seq: 5,
        room: makeRoom(5),
        events: [
          {
            type: 'save_loaded',
            phase: 'seat_claim',
            trackId: 'interlagos-f1',
            trackName: 'Interlagos (Grow F-1)',
          },
          {
            type: 'lap_completed',
            pilotId: 'pilot-1',
            lap: 1,
            totalLaps: 7,
            tiresWearDelta: 0,
            finishedRace: false,
          },
        ],
      });
      ws.receive({
        type: 'state_update',
        seq: 6,
        room: makeRoom(6),
        events: [
          { type: 'race_paused' },
          { type: 'race_resumed', phase: 'racing' },
          { type: 'pilot_joined', pilotId: 'pilot-3', name: 'Nelson', color: 'blue' },
          { type: 'pilot_updated', pilotId: 'pilot-3', name: 'Nelsinho', color: 'blue' },
          { type: 'pilot_left', pilotId: 'pilot-3' },
          { type: 'pilot_removed', pilotId: 'pilot-3' },
          {
            type: 'settings_updated',
            settings: makeRoom(6).settings,
          },
          {
            type: 'track_selected',
            trackId: 'interlagos-f1',
            trackName: 'Interlagos',
            trackHash: 'b'.repeat(64),
          },
          { type: 'tire_chosen', pilotId: 'pilot-1', tireType: 'rain' },
          { type: 'seat_claimed', pilotId: 'pilot-1' },
          { type: 'seat_released', pilotId: 'pilot-1' },
          { type: 'oil_straightened', pilotId: 'pilot-1', direction: 2, to: { q: 5, r: -7 } },
          { type: 'stayed_stopped', pilotId: 'pilot-2', to: { q: 6, r: -9 }, reason: 'pit' },
          { type: 'race_canceled' },
          { type: 'new_race_ready' },
          { type: 'room_reset' },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(0);
    unmount();
  });

  it('suppresses playCue calls while 🔊 SFX toggle is off and restores them when toggled back on', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    const sfxBtn = await screen.findByRole('button', { name: 'Efeitos sonoros' });
    expect(sfxBtn).toHaveAttribute('aria-pressed', 'true');

    // Toggle off
    fireEvent.click(sfxBtn);
    expect(sfxBtn).toHaveAttribute('aria-pressed', 'false');
    expect(fakeAudio.sfxEnabledCalls.at(-1)).toBe(false);

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'gravel_trap',
            pilotId: 'pilot-1',
            highSpeed: false,
            gravelExitHex: { q: 5, r: -10 },
            gravelDir: 3,
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(0);

    // Toggle back on
    fireEvent.click(sfxBtn);
    expect(sfxBtn).toHaveAttribute('aria-pressed', 'true');
    expect(fakeAudio.sfxEnabledCalls.at(-1)).toBe(true);

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3),
        events: [
          {
            type: 'oil_spin',
            pilotId: 'pilot-1',
            to: { q: 5, r: -10 },
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([{ cue: 'oil_spin' }]);
    unmount();
  });
});

describe('BoardApp — efeitos sonoros do fluxo da corrida (#53)', () => {
  beforeEach(() => {
    MockWS.instances = [];
    window.localStorage.clear();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it('plays launch_dice at t=0 followed by launch_go or launch_stall after 220ms, flushes on next live state_update, and cancels on snapshot/undo/unmount', async () => {
    vi.useFakeTimers();
    try {
      const { fakeAudio, unmount } = renderBoardWithFakeAudio();
      await act(async () => {
        await Promise.resolve();
        await Promise.resolve();
        await Promise.resolve();
        await Promise.resolve();
      });
      const ws = MockWS.instances[0];
      expect(ws).toBeDefined();

      // 1. launch_rolled (launched: true) -> launch_dice at t=0, launch_go at t=220ms
      act(() => {
        ws.open();
        ws.receive({
          type: 'state_update',
          seq: 2,
          room: makeRoom(2),
          events: [
            {
              type: 'launch_rolled',
              pilotId: 'pilot-1',
              dice: [4, 5],
              sum: 9,
              launched: true,
              gear: 1,
              from: { q: 5, r: -11 },
              to: { q: 5, r: -10 },
            },
          ],
        });
      });

      expect(fakeAudio.cueCalls).toEqual([{ cue: 'launch_dice' }]);

      act(() => {
        vi.advanceTimersByTime(219);
      });
      expect(fakeAudio.cueCalls).toEqual([{ cue: 'launch_dice' }]);

      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(fakeAudio.cueCalls).toEqual([
        { cue: 'launch_dice' },
        { cue: 'launch_go' },
      ]);

      // 2. launch_rolled (launched: false) -> launch_dice at t=0, launch_stall at t=220ms
      act(() => {
        ws.receive({
          type: 'state_update',
          seq: 3,
          room: makeRoom(3),
          events: [
            {
              type: 'launch_rolled',
              pilotId: 'pilot-2',
              dice: [1, 2],
              sum: 3,
              launched: false,
              gear: 0,
              from: { q: 6, r: -9 },
              to: { q: 6, r: -9 },
            },
          ],
        });
      });

      expect(fakeAudio.cueCalls).toEqual([
        { cue: 'launch_dice' },
        { cue: 'launch_go' },
        { cue: 'launch_dice' },
      ]);

      act(() => {
        vi.advanceTimersByTime(220);
      });
      expect(fakeAudio.cueCalls).toEqual([
        { cue: 'launch_dice' },
        { cue: 'launch_go' },
        { cue: 'launch_dice' },
        { cue: 'launch_stall' },
      ]);

      // 3. Another live state_update arriving before 220ms flushes pending launch_go immediately
      act(() => {
        ws.receive({
          type: 'state_update',
          seq: 4,
          room: makeRoom(4),
          events: [
            {
              type: 'launch_rolled',
              pilotId: 'pilot-1',
              dice: [5, 6],
              sum: 11,
              launched: true,
              gear: 1,
              from: { q: 5, r: -11 },
              to: { q: 5, r: -10 },
            },
          ],
        });
        vi.advanceTimersByTime(100);
        ws.receive({
          type: 'state_update',
          seq: 5,
          room: makeRoom(5),
          events: [
            {
              type: 'pit_action',
              pilotId: 'pilot-2',
              pitAction: 'entered_pit_stop',
            },
          ],
        });
      });

      expect(fakeAudio.cueCalls).toEqual([
        { cue: 'launch_dice' },
        { cue: 'launch_go' },
        { cue: 'launch_dice' },
        { cue: 'launch_stall' },
        { cue: 'launch_dice' },
        { cue: 'launch_go' },
        { cue: 'pit_stop' },
      ]);

      // 4. snapshot / resync / undo_applied / save_loaded / unmount cancel pending launch_go/launch_stall
      act(() => {
        ws.receive({
          type: 'state_update',
          seq: 6,
          room: makeRoom(6),
          events: [
            {
              type: 'launch_rolled',
              pilotId: 'pilot-1',
              dice: [3, 4],
              sum: 7,
              launched: true,
              gear: 1,
              from: { q: 5, r: -11 },
              to: { q: 5, r: -10 },
            },
          ],
        });
        ws.receive({ type: 'snapshot', room: makeRoom(7) });
        vi.advanceTimersByTime(300);
      });
      expect(fakeAudio.cueCalls).toHaveLength(8); // only launch_dice from seq 6

      act(() => {
        ws.receive({
          type: 'state_update',
          seq: 8,
          room: makeRoom(8),
          events: [
            {
              type: 'launch_rolled',
              pilotId: 'pilot-2',
              dice: [1, 1],
              sum: 2,
              launched: false,
              gear: 0,
              from: { q: 6, r: -9 },
              to: { q: 6, r: -9 },
            },
          ],
        });
        ws.receive({
          type: 'state_update',
          seq: 9,
          room: makeRoom(9),
          events: [
            {
              type: 'undo_applied',
              revertedSeq: 8,
              undoDepth: 0,
              revertedEventsCount: 1,
            },
          ],
        });
        vi.advanceTimersByTime(300);
      });
      expect(fakeAudio.cueCalls).toHaveLength(9); // only launch_dice from seq 8

      act(() => {
        ws.receive({
          type: 'state_update',
          seq: 10,
          room: makeRoom(10),
          events: [
            {
              type: 'launch_rolled',
              pilotId: 'pilot-2',
              dice: [2, 2],
              sum: 4,
              launched: false,
              gear: 0,
              from: { q: 6, r: -9 },
              to: { q: 6, r: -9 },
            },
          ],
        });
        ws.receive({
          type: 'resync',
          currentSeq: 11,
          oldestSeq: 1,
          truncated: false,
          transitions: [],
          room: makeRoom(11),
        });
        vi.advanceTimersByTime(300);
      });
      expect(fakeAudio.cueCalls).toHaveLength(10); // only launch_dice from seq 10

      act(() => {
        ws.receive({
          type: 'state_update',
          seq: 12,
          room: makeRoom(12),
          events: [
            {
              type: 'launch_rolled',
              pilotId: 'pilot-1',
              dice: [3, 5],
              sum: 8,
              launched: true,
              gear: 1,
              from: { q: 5, r: -11 },
              to: { q: 5, r: -10 },
            },
          ],
        });
        ws.receive({
          type: 'state_update',
          seq: 13,
          room: { ...makeRoom(13), phase: 'seat_claim' },
          events: [
            {
              type: 'save_loaded',
              phase: 'seat_claim',
              trackId: 'interlagos-f1',
              trackName: 'Interlagos (Grow F-1)',
            },
          ],
        });
        vi.advanceTimersByTime(300);
      });
      expect(fakeAudio.cueCalls).toHaveLength(11); // only launch_dice from seq 12

      act(() => {
        ws.receive({
          type: 'state_update',
          seq: 14,
          room: makeRoom(14),
          events: [
            {
              type: 'launch_rolled',
              pilotId: 'pilot-1',
              dice: [2, 5],
              sum: 7,
              launched: true,
              gear: 1,
              from: { q: 5, r: -11 },
              to: { q: 5, r: -10 },
            },
          ],
        });
      });
      unmount();
      act(() => {
        vi.advanceTimersByTime(300);
      });
      expect(fakeAudio.cueCalls).toHaveLength(12); // only launch_dice from seq 14
    } finally {
      vi.useRealTimers();
    }
  });

  it('plays race_finish and transitions music mode to finished on race_finished', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    const finishedRoom = {
      ...makeRoom(2),
      phase: 'finished' as const,
      race: { ...makeRace(), phase: 'finished' as const },
    };

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: finishedRoom,
        events: [
          {
            type: 'race_finished',
            standings: finishedRoom.race.standings,
            reason: 'all_finished',
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([{ cue: 'race_finish' }]);
    await waitFor(() => expect(fakeAudio.musicModes.at(-1)).toBe('finished'));

    unmount();
  });

  it('plays rain on weather_routine rain and produces zero cues on weather_routine sun', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'weather_routine',
            weather: 'sun',
            activeWeatherPoint: 2,
            triggerLap: 2,
            sunCount: 5,
            rainCount: 6,
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(0);

    act(() => {
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3),
        events: [
          {
            type: 'weather_routine',
            weather: 'rain',
            activeWeatherPoint: 3,
            triggerLap: 3,
            sunCount: 5,
            rainCount: 5,
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([{ cue: 'rain' }]);
    unmount();
  });

  it('plays pit_stop on pit_action and abandon on car_abandoned and pilot_abandoned', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'state_update',
        seq: 2,
        room: makeRoom(2),
        events: [
          {
            type: 'pit_action',
            pilotId: 'pilot-1',
            pitAction: 'entered_pit_stop',
          },
          {
            type: 'car_abandoned',
            pilotId: 'pilot-1',
            reason: 'tires',
            abandonOrder: 1,
          },
          {
            type: 'pilot_abandoned',
            pilotId: 'pilot-2',
            reason: 'manual',
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toEqual([
      { cue: 'pit_stop' },
      { cue: 'abandon' },
      { cue: 'abandon' },
    ]);

    unmount();
  });

  it('suppresses race-flow SFX on undo_applied, save_loaded, and snapshot/resync', async () => {
    const { fakeAudio, unmount } = renderBoardWithFakeAudio();
    await waitFor(() => expect(MockWS.instances.length).toBeGreaterThan(0));
    const ws = MockWS.instances[0];

    act(() => {
      ws.open();
      ws.receive({
        type: 'snapshot',
        room: { ...makeRoom(2), phase: 'finished' },
      });
      ws.receive({
        type: 'state_update',
        seq: 3,
        room: makeRoom(3),
        events: [
          {
            type: 'undo_applied',
            revertedSeq: 2,
            undoDepth: 0,
            revertedEventsCount: 1,
          },
          {
            type: 'launch_rolled',
            pilotId: 'pilot-1',
            dice: [4, 5],
            sum: 9,
            launched: true,
            gear: 1,
            from: { q: 5, r: -11 },
            to: { q: 5, r: -10 },
          },
          {
            type: 'pit_action',
            pilotId: 'pilot-1',
            pitAction: 'pit_repair',
          },
          {
            type: 'weather_routine',
            weather: 'rain',
            activeWeatherPoint: 2,
            triggerLap: 2,
            sunCount: 5,
            rainCount: 5,
          },
          {
            type: 'car_abandoned',
            pilotId: 'pilot-1',
            reason: 'suspension',
            abandonOrder: 1,
          },
          {
            type: 'race_finished',
            standings: makeRace().standings,
            reason: 'all_finished',
          },
        ],
      });
    });

    expect(fakeAudio.cueCalls).toHaveLength(0);
    unmount();
  });
});
