# Copyright 2026 Google LLC
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.

FROM golang:1.27-trixie AS golang
# Pre-build covdata into GOTOOLDIR so concurrent `go test -cover` invocations
# do not race on Go's on-demand tool cache (https://github.com/golang/go/issues/78204).
RUN tool_dir="$(go env GOTOOLDIR)" && \
    if [ ! -x "${tool_dir}/covdata" ]; then \
      go build -C "$(go env GOROOT)/src/cmd" -o "${tool_dir}/covdata" ./covdata; \
    fi

FROM node:26-trixie

COPY --from=golang /usr/local/go /usr/local/go
ENV PATH="/usr/local/go/bin:${PATH}"
ENV GOPATH="/go"
ENV PATH="${GOPATH}/bin:${PATH}"

RUN apt-get update && apt-get install -y \
    jq \
    make \
    git \
    curl \
    chromium \
    fonts-dejavu-core \
    fonts-liberation \
    fonts-noto-cjk \
    libgl1 \
    libegl1 \
    libgles2 \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/*

ENV CHROME_BIN=/usr/bin/chromium
