package api

import "github.com/gin-gonic/gin"

func (s *Server) categories(c *gin.Context) {
	rows := []Category{}
	if err := s.db(c).Where("user_id = ? OR user_id IS NULL", owner(c)).Order("name,id").Find(&rows).Error; err != nil {
		dbError(c, err)
		return
	}
	c.JSON(200, rows)
}
func (s *Server) createCategory(c *gin.Context) {
	var in struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if !bind(c, &in) {
		return
	}
	in.Name = clean(in.Name)
	if len(in.Name) < 1 || len(in.Name) > 80 || !validType(in.Type) {
		fail(c, 400, "name and INCOME or EXPENSE type required")
		return
	}
	id := owner(c)
	row := Category{Name: in.Name, Type: in.Type, UserID: &id}
	// Default category names remain unambiguous in the name-based transaction API.
	var n int64
	if err := s.db(c).Model(&Category{}).Where("lower(name)=lower(?) AND user_id IS NULL", in.Name).Count(&n).Error; err != nil {
		dbError(c, err)
		return
	}
	if n > 0 {
		fail(c, 409, "default category already exists")
		return
	}
	if err := s.db(c).Create(&row).Error; err != nil {
		dbError(c, err)
		return
	}
	c.JSON(201, row)
}
func (s *Server) deleteCategory(c *gin.Context) {
	result := s.db(c).Where("user_id=? AND lower(name)=lower(?)", owner(c), c.Param("name")).Delete(&Category{})
	if result.Error != nil {
		dbError(c, result.Error)
		return
	}
	if result.RowsAffected == 0 {
		fail(c, 404, "custom category not found")
		return
	}
	c.Status(204)
}
