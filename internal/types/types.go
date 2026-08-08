// Copyright 2026 Andrew and contributors. Licensed under Apache-2.0. See LICENSE.

package types

type GraphQLResponse struct {
	Data   string `json:"data"`
	Errors string `json:"errors"`
}
