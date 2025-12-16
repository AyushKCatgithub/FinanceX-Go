package api

import (
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"strconv"
)

func (s *Server) saveGoal(c *gin.Context) {
	var in struct {
		GoalName   string     `json:"goalName"`
		GoalAmount moneyInput `json:"goalAmount"`
		TargetDate string     `json:"targetDate"`
	}
	if !bind(c, &in) {
		return
	}
	in.GoalName = clean(in.GoalName)
	date, err := dateOnly(in.TargetDate)
	if err != nil || date < today() || !validMoney(in.GoalAmount.Decimal) || len(in.GoalName) < 1 || len(in.GoalName) > 120 {
		fail(c, 400, "goalName, positive goalAmount with at most two decimals and targetDate today or later required")
		return
	}
	row := Goal{UserID: owner(c), GoalName: in.GoalName, TargetAmount: in.GoalAmount.Decimal, StartDate: today(), TargetDate: date}
	if c.Request.Method == "PUT" {
		id, ok := pathID(c)
		if !ok {
			return
		}
		result := s.db(c).Model(&Goal{}).Where("id=? AND user_id=?", id, owner(c)).Updates(map[string]any{"goal_name": row.GoalName, "target_amount": row.TargetAmount, "target_date": date})
		if result.Error != nil {
			dbError(c, result.Error)
			return
		}
		if result.RowsAffected == 0 {
			fail(c, 404, "goal not found")
			return
		}
		if err = s.db(c).Select("id,user_id,goal_name,target_amount,to_char(start_date,'YYYY-MM-DD') AS start_date,to_char(target_date,'YYYY-MM-DD') AS target_date").First(&row, id).Error; err != nil {
			dbError(c, err)
			return
		}
		c.JSON(200, row)
		return
	}
	if err = s.db(c).Create(&row).Error; err != nil {
		dbError(c, err)
		return
	}
	c.JSON(201, row)
}

func (s *Server) goals(c *gin.Context) {
	limit, ok := pageLimit(c)
	if !ok {
		return
	}
	afterID := int64(0)
	if raw := c.Query("afterId"); raw != "" {
		var err error
		afterID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || afterID < 0 {
			fail(c, 400, "invalid afterId")
			return
		}
	}
	// One aggregate query for all returned goals; future transactions cannot inflate progress.
	var rows []struct {
		Goal
		CurrentProgress   decimal.Decimal `json:"currentProgress"`
		RemainingProgress decimal.Decimal `json:"remainingProgress"`
		CurrentPercentage decimal.Decimal `json:"currentPercentage"`
	}
	err := s.db(c).Raw(`SELECT g.id,g.goal_name,g.target_amount,to_char(g.start_date,'YYYY-MM-DD') AS start_date,to_char(g.target_date,'YYYY-MM-DD') AS target_date,
 COALESCE(p.net,0) AS current_progress,
 GREATEST(g.target_amount-COALESCE(p.net,0),0) AS remaining_progress,
 LEAST(GREATEST(COALESCE(p.net,0)/g.target_amount*100,0),100) AS current_percentage
 FROM (SELECT * FROM goals WHERE user_id=? AND id>? ORDER BY id LIMIT ?) g
 LEFT JOIN LATERAL (SELECT sum(CASE WHEN type='INCOME' THEN amount ELSE -amount END) AS net FROM transactions
 WHERE user_id=g.user_id AND date>=g.start_date AND date<=LEAST(g.target_date,(CURRENT_TIMESTAMP AT TIME ZONE 'UTC')::date)) p ON true ORDER BY g.id`, owner(c), afterID, limit).Scan(&rows).Error
	if err != nil {
		dbError(c, err)
		return
	}
	if rows == nil {
		c.JSON(200, []any{})
		return
	}
	c.JSON(200, rows)
}
func (s *Server) deleteGoal(c *gin.Context) {
	id, ok := pathID(c)
	if !ok {
		return
	}
	result := s.db(c).Where("id=? AND user_id=?", id, owner(c)).Delete(&Goal{})
	if result.Error != nil {
		dbError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		fail(c, 404, "goal not found")
		return
	}
	c.Status(204)
}
