// Copyright 2026 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package cloudlb_impl

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/formtask"
	"github.com/GoogleCloudPlatform/khi/pkg/core/inspection/gcpqueryutil"
	inspectionmetadata "github.com/GoogleCloudPlatform/khi/pkg/core/inspection/metadata"
	coretask "github.com/GoogleCloudPlatform/khi/pkg/core/task"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/cloudlb"
	"github.com/GoogleCloudPlatform/khi/pkg/task/inspection/googlecloud/gcpcommon"
)

const priorityForCloudLBGroup = gcpcommon.FormBasePriority + 11000

var l7StatusFilterAliasMap = gcpqueryutil.SetFilterAliasToItemsMap{
	"error": {"4xx", "5xx"},
}

var l7StatusFilterOptions = []inspectionmetadata.SetParameterFormFieldOptionItem{
	{ID: "@any", Description: "[Alias] Matches any HTTP status code"},
	{ID: "@error", Description: "[Alias] Matches 4xx and 5xx HTTP status codes"},
	{ID: "2xx", Description: "Successful responses (200-299)"},
	{ID: "3xx", Description: "Redirection responses (300-399)"},
	{ID: "4xx", Description: "Client error responses (400-499)"},
	{ID: "5xx", Description: "Server error responses (500-599)"},
}

// inputL7StatusFilterTask is the form task specifying HTTP status codes or classes used to filter Cloud LB L7 access logs.
var inputL7StatusFilterTask = formtask.DefineSetForm(
	cloudlb.InputL7StatusFilterTaskID,
	priorityForCloudLBGroup+1000,
	"Cloud LB L7 HTTP status",
	"HTTP status classes (1xx-5xx) or exact status codes (100-599) used to filter Cloud LB L7 access logs. Prefix with '-' to exclude (for example, '@any -2xx').",
	func(b *coretask.Binder) formtask.SetFormSpec[*gcpqueryutil.SetFilterParseResult] {
		return formtask.SetFormSpec[*gcpqueryutil.SetFilterParseResult]{
			DefaultValue:     formtask.PreviousOrConstantDefaultValue([]string{"@any", "-2xx"}),
			DisableAddAll:    formtask.ConstantBool(true),
			DisableRemoveAll: formtask.ConstantBool(true),
			AllowCustomValue: formtask.ConstantBool(true),
			Options: func(ctx context.Context, previousValues []string) ([]inspectionmetadata.SetParameterFormFieldOptionItem, error) {
				return l7StatusFilterOptions, nil
			},
			Validator: func(ctx context.Context, value []string) (string, error) {
				result, err := parseL7StatusFilter(value)
				if err != nil {
					return "", err
				}
				return result.ValidationError, nil
			},
			Converter: func(ctx context.Context, value []string) (*gcpqueryutil.SetFilterParseResult, error) {
				return parseL7StatusFilter(value)
			},
		}
	},
)

// parseL7StatusFilter parses and validates a list of HTTP status filter tokens such as "@any", "-2xx", or "503".
func parseL7StatusFilter(tokens []string) (*gcpqueryutil.SetFilterParseResult, error) {
	result, err := gcpqueryutil.ParseSetFilter(strings.Join(tokens, " "), l7StatusFilterAliasMap, true, true, true)
	if err != nil {
		return nil, err
	}
	if result.ValidationError != "" {
		return result, nil
	}
	if msg := validateL7StatusItems(result.Additives); msg != "" {
		result.ValidationError = msg
		return result, nil
	}
	if msg := validateL7StatusItems(result.Subtractives); msg != "" {
		result.ValidationError = msg
	}
	return result, nil
}

func validateL7StatusItems(items []string) string {
	for _, item := range items {
		if _, ok := formatHTTPStatusClause(item); !ok {
			return fmt.Sprintf("invalid HTTP status filter %q: expected 1xx-5xx or an exact status code between 100 and 599", item)
		}
	}
	return ""
}

// formatHTTPStatusClause converts a normalized lowercase status token ("2xx" or "503") into a Cloud Logging filter clause.
func formatHTTPStatusClause(token string) (string, bool) {
	if len(token) == 3 && token[1] == 'x' && token[2] == 'x' && token[0] >= '1' && token[0] <= '5' {
		classDigit := int(token[0] - '0')
		return fmt.Sprintf("(httpRequest.status>=%d AND httpRequest.status<=%d)", classDigit*100, classDigit*100+99), true
	}
	code, err := strconv.Atoi(token)
	if err != nil || len(token) != 3 || code < 100 || code > 599 {
		return "", false
	}
	return fmt.Sprintf("httpRequest.status=%d", code), true
}
