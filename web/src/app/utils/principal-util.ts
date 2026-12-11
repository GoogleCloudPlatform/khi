/**
 * Copyright 2026 Google LLC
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

/**
 * Classification of an acting Kubernetes principal derived from its username prefix.
 */
export enum PrincipalType {
  System = 'System',
  Node = 'Node',
  ServiceAccount = 'SA',
  User = 'User',
  Invalid = 'Invalid',
  NotAvailable = 'N/A',
}

/**
 * Structured representation of a Kubernetes principal with its type badge, shortened display name, and raw full string.
 */
export interface ResourceOperatorPrincipal {
  /** Classified principal category used for badge text and styling. */
  readonly type: PrincipalType;
  /** Trimmed full principal string from the revision record. */
  readonly full: string;
  /** Display-friendly principal string with well-known Kubernetes prefixes stripped. */
  readonly short: string;
}

const SERVICE_ACCOUNT_PREFIX = 'system:serviceaccount:';
const NODE_PREFIX = 'system:node:';
const SYSTEM_PREFIX = 'system:';

/**
 * Parses a Kubernetes principal string (for example, 'system:serviceaccount:...') into a structured ResourceOperatorPrincipal.
 */
export function parsePrincipal(value: string): ResourceOperatorPrincipal {
  const trimmed = value.trim();
  if (trimmed === '') {
    return {
      type: PrincipalType.NotAvailable,
      full: '',
      short: '',
    };
  }
  if (trimmed.startsWith(SERVICE_ACCOUNT_PREFIX)) {
    return {
      type: PrincipalType.ServiceAccount,
      full: trimmed,
      short: trimmed.slice(SERVICE_ACCOUNT_PREFIX.length),
    };
  }
  if (trimmed.startsWith(NODE_PREFIX)) {
    return {
      type: PrincipalType.Node,
      full: trimmed,
      short: trimmed.slice(NODE_PREFIX.length),
    };
  }
  if (trimmed.startsWith(SYSTEM_PREFIX)) {
    return {
      type: PrincipalType.System,
      full: trimmed,
      short: trimmed.slice(SYSTEM_PREFIX.length),
    };
  }
  return {
    type: PrincipalType.User,
    full: trimmed,
    short: trimmed,
  };
}
