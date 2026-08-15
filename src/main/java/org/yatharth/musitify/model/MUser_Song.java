package org.yatharth.musitify.model;

import lombok.AllArgsConstructor;
import lombok.Data;
import lombok.NoArgsConstructor;

@AllArgsConstructor
@NoArgsConstructor
@Data
public class MUser_Song {
    private String song_id;
    private String user_id;
    private long liked_on;
}
