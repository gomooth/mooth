use water_charge;

create table payee_accounts
(
    id                         int unsigned auto_increment
        primary key,
    organization_id            int unsigned                       not null,
    wechat_partner_merchant_enabled tinyint(1)                        null comment '是否启用微信服务商特约商户',
    wechat_partner_merchant_id varchar(32)                        null comment '微信服务商特约商户ID',
    personal_qrcode_enabled       tinyint(1)                       null comment '是否启用个人收款码',
    personal_qrcode_path       varchar(256)                       null comment '个人收款码',
    state tinyint(2) not null default 0 comment '状态：-1-无效，0-未知，1-有效',
    created_at                 datetime default current_timestamp not null,
    updated_at                 datetime default current_timestamp not null on update current_timestamp,
    deleted_at                 datetime                           null,
    constraint uk_org
        unique (organization_id)
)
    comment '收款账户';


CREATE TABLE `order_items` (
    id INT PRIMARY KEY AUTO_INCREMENT,
    `order_id` INT UNSIGNED NOT NULL COMMENT '订单ID',
    product_id INT NOT NULL COMMENT '产品ID',
    product_name VARCHAR(100) NOT NULL COMMENT '产品名称',
    `product_price` DECIMAL(10,2) NOT NULL COMMENT '产品单价',
    state tinyint(2) not null default 0 comment '状态：-1-无效，0-未知，1-有效',
    quantity INT NOT NULL COMMENT '数量',
    subtotal DECIMAL(10,2) NOT NULL COMMENT '小计',
    specs JSON COMMENT '产品规格',
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP COMMENT '创建时间',
    INDEX idx_order_id (order_id),
    INDEX idx_product_id (product_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci COMMENT='订单项表';

use `water_log`;

create table user_notice_states
(
    id                    int unsigned auto_increment
        primary key,
    user_id               int unsigned                       not null,
    last_surplus_alert_at datetime                           null comment '最近余额不足告警通知时间（充值后检查清空）',
    last_arrearage_at     datetime                           null comment '最近欠费提醒时间（充值后检查清空）',
    created_at            datetime default CURRENT_TIMESTAMP not null,
    updated_at            datetime default CURRENT_TIMESTAMP not null on update CURRENT_TIMESTAMP,
    deleted_at            datetime                           null,
    constraint uk_user
        unique (user_id)
)
    comment '用户通知状态';

CREATE TABLE `user_groups` (
  `id` INT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  `name` VARCHAR(255) NOT NULL COMMENT '名称',
  `email` VARCHAR(255) NOT NULL COMMENT '邮箱',
  `phone` VARCHAR(20) COMMENT '电话',
  `group_id` INT NOT NULL COMMENT '组ID',
  `department_id` INT NOT NULL COMMENT '部门ID',
    state tinyint(2) not null default 0 comment '状态：-1-无效，0-未知，1-有效',
  `created_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY `idx_email` (`email`),
  KEY `idx_name` (`name`),
  KEY `idx_phone` (`phone`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户组';



