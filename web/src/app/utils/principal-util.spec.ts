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

import {
  parsePrincipal,
  PrincipalType,
  ResourceOperatorPrincipal,
} from 'src/app/utils/principal-util';

describe('parsePrincipal', () => {
  interface ParsePrincipalCase {
    readonly desc: string;
    readonly input: string;
    readonly want: ResourceOperatorPrincipal;
  }

  const cases: readonly ParsePrincipalCase[] = [
    {
      desc: 'returns empty NotAvailable metadata for an empty principal string',
      input: '',
      want: {
        type: PrincipalType.NotAvailable,
        full: '',
        short: '',
      },
    },
    {
      desc: 'strips system:serviceaccount: prefix for service account principals',
      input: 'system:serviceaccount:kube-system:default',
      want: {
        type: PrincipalType.ServiceAccount,
        full: 'system:serviceaccount:kube-system:default',
        short: 'kube-system:default',
      },
    },
    {
      desc: 'strips system:node: prefix for node principals',
      input: 'system:node:gke-cluster-pool-123',
      want: {
        type: PrincipalType.Node,
        full: 'system:node:gke-cluster-pool-123',
        short: 'gke-cluster-pool-123',
      },
    },
    {
      desc: 'strips system: prefix for Kubernetes control-plane system principals',
      input: 'system:kube-controller-manager',
      want: {
        type: PrincipalType.System,
        full: 'system:kube-controller-manager',
        short: 'kube-controller-manager',
      },
    },
    {
      desc: 'classifies unprefixed email or username principals as User',
      input: 'user@example.com',
      want: {
        type: PrincipalType.User,
        full: 'user@example.com',
        short: 'user@example.com',
      },
    },
    {
      desc: 'strips only the leading prefix when the remainder repeats the prefix token',
      input: 'system:node:system:node:custom',
      want: {
        type: PrincipalType.Node,
        full: 'system:node:system:node:custom',
        short: 'system:node:custom',
      },
    },
    {
      desc: 'returns empty NotAvailable metadata for a whitespace-only principal string',
      input: '   \t\n  ',
      want: {
        type: PrincipalType.NotAvailable,
        full: '',
        short: '',
      },
    },
    {
      desc: 'trims leading and trailing whitespace before classifying principal prefixes',
      input: '  system:serviceaccount:kube-system:default  ',
      want: {
        type: PrincipalType.ServiceAccount,
        full: 'system:serviceaccount:kube-system:default',
        short: 'kube-system:default',
      },
    },
  ];

  for (const tc of cases) {
    // Verifies parsePrincipal classifies the principal prefix and derives the shortened label accurately.
    it(tc.desc, () => {
      const got = parsePrincipal(tc.input);

      expect(got).toEqual(tc.want);
    });
  }
});
