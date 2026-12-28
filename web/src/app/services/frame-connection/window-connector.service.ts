/**
 * Copyright 2024 Google LLC
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

import { Injectable, InjectionToken, inject } from '@angular/core';
import {
  filter,
  Observable,
  ReplaySubject,
  Subscription,
  takeUntil,
} from 'rxjs';

import { randomString } from '../../utils/random';

export const WINDOW_CONNECTION_PROVIDER = new InjectionToken(
  'window-connection-provider',
);

export interface KHIWindowPacket<T> {
  type: string;
  sessionId?: number;
  sourceFrameId?: string;
  destinationFrameId?: string;
  data: T;
}

export interface WindowConnectionProvider {
  send(data: KHIWindowPacket<unknown>): void;
  receive(): Observable<KHIWindowPacket<unknown>>;
}

interface SessionCreateMessage {
  sessionId: number;
}

/**
 * Coordinates session ownership and inter-frame message passing across browser windows.
 * Each window receives a unique frame ID to identify message sources and destinations,
 * ensuring at most one window owns any given session ID.
 */
@Injectable({ providedIn: 'root' })
export class WindowConnectorService {
  private readonly connectionProvider = inject<WindowConnectionProvider>(
    WINDOW_CONNECTION_PROVIDER,
  );

  sessionId = -1;

  readonly sessionEstablished = new ReplaySubject(1);

  readonly frameId: string = '';

  private messageSource: Observable<KHIWindowPacket<unknown>>;

  private exclusiveSessionSubscription?: Subscription;

  constructor() {
    this.frameId = randomString();
    this.messageSource = this.connectionProvider.receive().pipe(
      filter(
        (message) =>
          message.sessionId === undefined || // The first message to join session / create session doesn't have session ID. it should be sent to all frames.
          message.sessionId === this.sessionId,
      ),
      filter((message) => message.sourceFrameId !== this.frameId), // Ignore message if the source is itself.
      filter(
        (
          message, // Ignore message not tagreting to my frame if the destination frame is specified
        ) =>
          typeof message.destinationFrameId === 'undefined' ||
          message.destinationFrameId == this.frameId,
      ),
    );
  }

  /**
   * Attempts to create a session with the given session ID.
   * Fails if another window already owns the same session ID, and rejects subsequent duplicate creation requests once owned.
   *
   * @returns True if session creation succeeded, or false if another window rejected it.
   */
  async createSession(sessionId: number): Promise<boolean> {
    this.broadcast<SessionCreateMessage>('CREATE_SESSION', { sessionId }, true);
    if ((await this.waitMessage('REJECT_CREATE_SESSION', 300)) !== null) {
      console.warn(`Session creation rejected for session ID: ${sessionId}`);
      return false;
    }

    this.sessionId = sessionId;
    this.subscribeSessionExclusiveMessages(sessionId);
    window.addEventListener('beforeunload', () => this.beforeUnload());
    this.sessionEstablished.next(1);
    this.sessionEstablished.complete();
    return true;
  }

  leaveSession() {
    this.broadcast('LEAVE_SESSION', {});
    this.sessionId = -1;
    this.exclusiveSessionSubscription?.unsubscribe();
  }

  receiver<T>(messageType: string): Observable<KHIWindowPacket<T>> {
    return this.messageSource.pipe(
      filter((message) => message.type === messageType),
    ) as Observable<KHIWindowPacket<T>>;
  }

  broadcast<T>(type: string, data: T, ignoreSession = false) {
    const packet: KHIWindowPacket<T> = {
      type,
      data,
      sourceFrameId: this.frameId,
    };
    if (!ignoreSession) {
      packet.sessionId = this.sessionId;
    }
    this.connectionProvider.send(packet);
  }

  unicast<T>(type: string, data: T, destinationFrameId: string) {
    // frameId should be unique in all frame. SessionID should be ignored.
    const packet: KHIWindowPacket<T> = {
      type,
      data,
      sourceFrameId: this.frameId,
      destinationFrameId,
    };
    this.connectionProvider.send(packet);
  }

  /**
   * Waits for receiving specific message for given time period.
   *
   * @returns The received message data when it comes within the timeout period. Returns `null` if the deadline exceeded.
   */
  async waitMessage<T>(
    type: string,
    timeout = 1000,
  ): Promise<KHIWindowPacket<T> | null> {
    const disposer = new ReplaySubject(1);

    const result = await Promise.race([
      this.waitFor(timeout, null),
      new Promise<KHIWindowPacket<T>>((resolve) => {
        this.receiver<T>(type)
          .pipe(takeUntil(disposer))
          .subscribe((d) => resolve(d));
      }),
    ]);
    disposer.next({});
    disposer.complete();
    return result;
  }

  private beforeUnload() {
    this.leaveSession();
  }

  /**
   * Registers a window message handler to reject duplicate session creation requests for the owned session ID.
   */
  private subscribeSessionExclusiveMessages(sessionId: number) {
    this.exclusiveSessionSubscription = this.receiver<SessionCreateMessage>(
      'CREATE_SESSION',
    )
      .pipe(filter((packet) => packet.data.sessionId === sessionId))
      .subscribe((packet) => {
        console.warn('Rejecting creating session for ', packet.data.sessionId);
        this.unicast('REJECT_CREATE_SESSION', {}, packet.sourceFrameId!);
      });
  }

  private waitFor<T>(msec: number, resolutionData: T): Promise<T> {
    return new Promise((resolve) => {
      setTimeout(() => {
        resolve(resolutionData);
      }, msec);
    });
  }
}
