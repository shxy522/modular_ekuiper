// Copyright 2022-2023 EMQ Technologies Co., Ltd.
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

package operator

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lf-edge/ekuiper/internal/conf"
	"github.com/lf-edge/ekuiper/internal/model"
	"github.com/lf-edge/ekuiper/internal/topo/context"
	"github.com/lf-edge/ekuiper/internal/xsql"
	"github.com/lf-edge/ekuiper/pkg/ast"
)

func TestGraphAggregatePreservesWindowForPick(t *testing.T) {
	ctx := context.WithValue(context.Background(), context.LoggerKey, conf.Log.WithField("rule", t.Name()))
	fv, afv := xsql.NewFunctionValuersForOp(nil)
	window := &xsql.WindowTuples{
		WindowRange: xsql.NewWindowRange(1000, 1600),
		Content: []xsql.TupleRow{
			&xsql.Tuple{Emitter: "demo", Message: model.Message{"temp": 20.0, "humidity": 30, "sin_temperature": 0.9}},
			&xsql.Tuple{Emitter: "demo", Message: model.Message{"temp": 30.0, "humidity": 40}},
		},
	}
	stmt, err := xsql.NewParser(strings.NewReader("SELECT avg(temp) AS avg_temp FROM demo")).Parse()
	require.NoError(t, err)
	agg := &FuncOp{IsAgg: true, Name: "avg_temp", CallExpr: stmt.Fields[0].Expr.(*ast.Call)}
	result := agg.Apply(ctx, window, fv, afv)
	require.IsType(t, window, result)
	// A direct sink and a downstream pick consume separate graph branches.
	rows, err := parseResult(result.(xsql.Collection).Clone(), true)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, 25.0, rows[0]["avg_temp"])
	require.Equal(t, 0.9, rows[0]["sin_temperature"])

	stmt, err = xsql.NewParser(strings.NewReader("SELECT avg_temp, humidity, window_end() AS win FROM demo")).Parse()
	require.NoError(t, err)
	pick := &ProjectOp{IsAggregate: xsql.IsAggStatement(stmt)}
	parseStmt(pick, stmt.Fields)
	rows, err = parseResult(pick.Apply(ctx, result, fv, afv), true)
	require.NoError(t, err)
	require.Equal(t, []map[string]interface{}{{"avg_temp": 25.0, "humidity": 30, "win": int64(1600)}}, rows)
}
