package main

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"

	"mp3duration"

	"github.com/bogem/id3v2"

	"net/url"
)

// User 结构体定义，用于映射数据库中的用户表结构
type User struct {
	ID        int       `gorm:"primary_key"`
	Username  string    `gorm:"unique;not null"`
	Password  string    `gorm:"not null"`
	Email     string    `gorm:"unique;not null"`
	CreatedAt time.Time `gorm:"default:CURRENT_TIMESTAMP"`
	UpdatedAt time.Time
}

type Music struct {
	ID       uint
	Title    string
	Album    string
	Artist   string
	Duration string // 存储时长，单位为秒
	Path     string // 存储文件路径
}

type DownloadRequest struct {
	Title string `json:"title"`
}

type MusicRecord struct {
	ID      uint `gorm:"primaryKey;autoIncrement"`
	MusicID uint `gorm:"not null"`
	UserID  int  `gorm:"not null"` // 关联用户 ID
}

// initDB 函数用于初始化数据库连接，返回数据库连接对象和可能出现的错误
func initDB() (*gorm.DB, error) {
	dsn := "swh:CYLdsb313499.@tcp(127.0.0.1:3306)/user_data?charset=utf8mb4&parseTime=True&loc=Local"
	// 根据实际情况修改dsn连接字符串
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{})
	if err != nil {
		return nil, err
	}
	return db, nil
}
func register(db *gorm.DB, c *gin.Context) {
	var user User
	if err := c.BindJSON(&user); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request data"})
		return
	}
	// 检查用户名和邮箱是否已存在
	var existingUser User
	if result := db.Where("username = ? OR email = ?", user.Username, user.Email).First(&existingUser); result.RowsAffected == 1 {
		if existingUser.Username == user.Username {
			c.JSON(http.StatusConflict, gin.H{"error": "Username already exists"})
		} else {
			c.JSON(http.StatusConflict, gin.H{"error": "Email already exists"})
		}
		return
	}

	// 加密密码
	hashedPassword, err := bcrypt.GenerateFromPassword([]byte(user.Password), bcrypt.DefaultCost)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to hash password"})
		return
	}
	user.Password = string(hashedPassword) // 存储哈希后的密码

	// 创建新用户
	if err := db.Create(&user).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to create user"})
		return
	}

	c.JSON(http.StatusCreated, gin.H{"message": "User registered successfully"})
}
func login(db *gorm.DB, c *gin.Context) {
	var userLogin struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.BindJSON(&userLogin); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request data"})
		return
	}

	var user User
	// 先查找用户，不比较密码
	result := db.Where("username = ?", userLogin.Username).First(&user)
	if result.Error != nil {
		// 如果没有找到用户，返回用户名或密码错误
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid username or password"})
		return
	}
	// 验证密码
	err := bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(userLogin.Password))
	if err != nil {
		// 如果密码不匹配，返回用户名或密码错误
		c.JSON(http.StatusUnauthorized, gin.H{"error": "Invalid username or password"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Logged in successfully"})
}
func secondsToMinSec(totalSeconds float64) string {
	// 计算分钟数
	minutes := int(totalSeconds / 60)
	// 计算剩余秒数
	seconds := int(math.Mod(totalSeconds, 60))

	// 格式化时间为 MM:SS
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

// getMusicInfo 读取MP3文件并获取音乐信息
func getMusicInfo(mp3FilePath string) (*Music, error) {
	tag, err := id3v2.Open(mp3FilePath, id3v2.Options{Parse: true})
	if err != nil {
		return nil, err
	}
	defer tag.Close()

	title := tag.Title()
	album := tag.Album()
	artist := tag.Artist()
	duration, err := mp3duration.Calculate(mp3FilePath)
	if err != nil {
		log.Fatal(err)
	}
	stime := secondsToMinSec(duration)
	return &Music{
		Title:    title,
		Album:    album,
		Artist:   artist,
		Duration: stime,
		Path:     mp3FilePath,
	}, nil
}

// addMusicToDB 将音乐信息添加到数据库
func addMusicToDB(db *gorm.DB, music *Music) error {
	if err := db.Create(music).Error; err != nil {
		return err
	}
	return nil
}

// scanMusicDirectory 读取音乐文件夹并将音乐信息存储到数据库
func scanMusicDirectory(db *gorm.DB, musicDir string) error {
	dir, err := os.Open(musicDir)
	if err != nil {
		return err
	}
	defer dir.Close()

	files, err := dir.Readdir(-1)
	if err != nil {
		return err
	}
	for _, file := range files {
		if file.IsDir() {
			continue
		}
		if filepath.Ext(file.Name()) == ".mp3" {
			mp3FilePath := filepath.Join(musicDir, file.Name())
			musicInfo, err := getMusicInfo(mp3FilePath)
			if err != nil {
				log.Printf("Failed to get music info for %s: %v", file.Name(), err)
				continue
			}

			if err := addMusicToDB(db, musicInfo); err != nil {
				log.Printf("Failed to store music info for %s: %v", file.Name(), err)
			}
		}
	}
	return nil
}

// 查询音乐数据
func getMusicList(db *gorm.DB) ([]Music, error) {
	var musicList []Music
	result := db.Find(&musicList)
	if result.Error != nil {
		return nil, result.Error
	}
	return musicList, nil
}
func handleGetMusic(db *gorm.DB, c *gin.Context) {
	// 查询音乐数据
	musicList, err := getMusicList(db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "Failed to query music data",
		})
		return
	}
	// 返回 JSON 数据
	c.JSON(http.StatusOK, musicList)
}

// 根据 ID 获取音乐文件路径
func getMusicFilePath(db *gorm.DB, id int) (string, error) {
	var music Music
	result := db.Where("id = ?", id).First(&music)
	if result.Error != nil {
		return "", result.Error
	}
	return music.Path, nil
}
func createUserTable(db *gorm.DB, username string) error {
	// 动态创建以用户名命名的表
	if !db.Migrator().HasTable(username) {
		err := db.Table(username).AutoMigrate(&MusicRecord{})
		if err != nil {
			return err
		}
		fmt.Printf("表 %s 创建成功\n", username)
	}
	return nil
}

func insertMusicID(db *gorm.DB, tableName string, musicID uint, userID int) error {
	var count int64
	db.Table(tableName).Where("music_id = ?", musicID).Count(&count)
	if count > 0 {
		return fmt.Errorf("音乐 ID 已存在")
	}
	// 创建 MusicRecord 实例
	record := MusicRecord{
		MusicID: musicID,
		UserID:  userID, // 关联用户 ID
	}
	// 使用 Table 方法指定表名并插入数据
	result := db.Table(tableName).Create(&record)
	return result.Error
}
func deleteMusicID(db *gorm.DB, tableName string, musicID uint, userID int) error {
	var count int64
	db.Table(tableName).Where("music_id = ? AND user_id = ?", musicID, userID).Count(&count)
	if count == 0 {
		return fmt.Errorf("音乐ID不存在")
	}
	// 创建 MusicRecord 实例
	record := MusicRecord{
		MusicID: musicID,
		UserID:  userID, // 关联用户 ID
	}
	result := db.Table(tableName).Where("music_id = ? AND user_id = ?", musicID, userID).Delete(&record)
	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return fmt.Errorf("没有记录被删除")
	}

	return nil
}
func findUserID(db *gorm.DB, username string) (int, error) {
	var user User
	result := db.Where("username = ?", username).First(&user)
	if result.Error != nil {
		return 0, result.Error
	}
	return user.ID, nil
}
func findMusicID(db *gorm.DB, musicName string) (int, error) {
	var music Music
	result := db.Where("Title = ?", musicName).First(&music)
	if result.Error != nil {
		return 0, result.Error
	}
	return int(music.ID), nil
}
func handleAddMusic(db *gorm.DB, c *gin.Context, tableName string) {
	// 解析请求体
	var request struct {
		Username string `json:"username" binding:"required"`
		MusicID  string `json:"music_id" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的请求体"})
		return
	}

	// 检查用户名合法性（防止 SQL 注入）
	if strings.ContainsAny(request.Username, " \t\n\r\\/'\"`;") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "用户名包含非法字符"})
		return
	}

	// 查找用户 ID
	userID, err := findUserID(db, request.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查找用户 ID 失败"})
		return
	}

	// 创建表（如果不存在）
	if err := createUserTable(db, tableName); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "创建表失败"})
		return
	}

	// 插入音乐 ID
	musicid, err := strconv.ParseUint(request.MusicID, 10, 32)
	if err != nil {
		fmt.Println("转换失败:", err)
		return
	}
	if err := insertMusicID(db, tableName, uint(musicid), userID); err != nil {
		if err.Error() == "音乐 ID 已存在" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Music ID already exists"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to insert music ID"})
		}
		return
	}

	// 返回成功响应
	c.JSON(http.StatusOK, gin.H{"message": "Music ID added successfully"})
}
func handleDeleteMusic(db *gorm.DB, c *gin.Context, tableName string) {
	// 解析请求体
	var request struct {
		Username  string `json:"username" binding:"required"`
		Musicname string `json:"musicname" binding:"required"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "无效的请求体"})
		return
	}

	// 检查用户名合法性（防止 SQL 注入）
	if strings.ContainsAny(request.Username, " \t\n\r\\/'\"`;") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "用户名包含非法字符"})
		return
	}

	// 查找用户 ID
	userID, err := findUserID(db, request.Username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查找用户 ID 失败"})
		return
	}

	// 删除音乐 ID
	musicid, err := findMusicID(db, request.Musicname)
	if err != nil {
		fmt.Println("转换失败:", err)
		return
	}
	if err := deleteMusicID(db, tableName, uint(musicid), userID); err != nil {
		if err.Error() == "音乐ID不存在" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Music ID not exists"})
		} else {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to delete music ID"})
		}
		return
	}

	// 返回成功响应
	c.JSON(http.StatusOK, gin.H{"message": "Music ID deleted successfully"})
}
func handleGetUserMusic(db *gorm.DB, c *gin.Context) {
	username := c.Query("username")
	if username == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "username is required"})
		return
	}
	// 查找用户 ID
	userID, err := findUserID(db, username)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查找用户 ID 失败"})
		return
	}
	var musicRecords []MusicRecord
	result := db.Where("user_id = ?", userID).Find(&musicRecords)
	if result.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to find music records"})
		return
	}

	// 提取 musicID
	var musicIDs []uint
	for _, record := range musicRecords {
		musicIDs = append(musicIDs, record.MusicID)
	}

	// 返回 musicID 列表
	c.JSON(http.StatusOK, gin.H{"music_ids": musicIDs})
}
func handleGetMusicId(db *gorm.DB, c *gin.Context) {
	rawQuery := c.Request.URL.RawQuery

	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		c.JSON(400, gin.H{"error": "invalid query"})
		return
	}
	// 注意：空键名需要特殊处理
	paramValue := values.Get("") // 获取空键名对应的值
	musicname, err := url.QueryUnescape(paramValue)
	if err != nil {
		c.JSON(400, gin.H{"error": "URL解码失败"})
		return
	}
	if musicname == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "musicname is required"})
		return
	}
	// 查找用户 ID
	musicID, err := findMusicID(db, musicname)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "查找音乐ID 失败"})
		return
	}

	// 返回 musicID 列表
	c.JSON(http.StatusOK, gin.H{"music_id": musicID})
}
func main() {
	db, err := initDB()
	if err != nil {
		log.Fatalf("数据库初始化失败: %v", err)
	}
	scanMusicDirectory(db, "./music")
	//自动迁移模式，用于自动创建数据库表
	// if err := db.AutoMigrate(&Music{}); err != nil {
	// 	log.Fatalf("error auto migrating database: %v", err)
	// }

	router := gin.Default()
	// // 示例路由，比如用于接收添加用户请求的POST路由（可根据实际需求完善）
	router.POST("/register", func(c *gin.Context) {
		register(db, c)
	})
	router.POST("/login", func(c *gin.Context) {
		login(db, c)
	})
	router.GET("/getmusic", func(c *gin.Context) {
		id := c.Query("id")
		if id == "" {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "ID is required",
			})
			return
		}
		// 将 ID 转换为整数
		var musicID int
		if _, err := fmt.Sscanf(id, "%d", &musicID); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "Invalid ID",
			})
			return
		}
		// 根据 ID 获取文件路径
		filePath, err := getMusicFilePath(db, musicID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{
				"error": "Failed to get music file path",
			})
			return
		}
		// 返回文件
		c.File(filePath)
	})
	router.GET("/musicinfos", func(c *gin.Context) {
		handleGetMusic(db, c) // 通过闭包传递 db
	})
	router.POST("/record_user_music", func(c *gin.Context) {
		handleAddMusic(db, c, "music_records")
	})
	router.POST("/delete_user_music", func(c *gin.Context) {
		handleDeleteMusic(db, c, "music_records")
	})
	router.GET("/get_user_music", func(c *gin.Context) {
		handleGetUserMusic(db, c) // 通过闭包传递 db
	})
	router.GET("/musicinfosByName", func(c *gin.Context) {
		handleGetMusicId(db, c) // 通过闭包传递 db
	})
	if err := router.Run("0.0.0.0:8080"); err != nil {
		log.Fatalf("服务器启动失败: %v", err)
	}

}
